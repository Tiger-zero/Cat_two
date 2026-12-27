"""Print a read-only dependency update report for the GitHub Actions summary."""

import json
import re
import shutil
import subprocess
import tempfile
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
LIMIT = 25


def query(args, directory, statuses=(0,)):
    result = subprocess.run(args, cwd=directory, capture_output=True, text=True, timeout=180)
    if result.returncode not in statuses:
        raise ValueError("command failed")
    return result


def row(name, current, latest):
    # Only bounded package names and versions may reach Markdown, never raw tool output.
    if not re.fullmatch(r"@?[A-Za-z0-9][A-Za-z0-9._~/-]{0,149}", name):
        raise ValueError("invalid package name")
    for version in (current, latest):
        if not re.fullmatch(r"v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.+-]+)?", version) or len(version) > 96:
            raise ValueError("invalid version")
    return name, current, latest


def go_updates():
    # With GOPROXY=off, go list -u silently omits all updates and exits 0.
    if query(["go", "env", "GOPROXY"], ROOT).stdout.strip() in ("", "off"):
        raise ValueError("module lookup disabled")
    # Go can populate missing checksums even in readonly mode. Isolate both files.
    with tempfile.TemporaryDirectory() as directory:
        for filename in ("go.mod", "go.sum"):
            shutil.copyfile(ROOT / filename, Path(directory) / filename)
        manifest = json.loads(query(["go", "mod", "edit", "-json"], directory).stdout)
        direct = {m["Path"]: m["Version"] for m in manifest["Require"] if not m.get("Indirect")}
        if not direct:
            raise ValueError("no direct modules")
        data = query(["go", "list", "-mod=readonly", "-m", "-u", "-json", *direct], directory).stdout

    # go list emits a stream of JSON objects, one per requested module.
    decoder = json.JSONDecoder()
    updates = []
    data = data.strip()
    while data:
        module, end = decoder.raw_decode(data)
        data = data[end:].lstrip()
        name = module["Path"]
        if "Error" in module or direct.pop(name) != module["Version"]:
            raise ValueError("inconsistent module data")
        if "Update" in module:
            update = module["Update"]
            if "Error" in update or update["Path"] != name:
                raise ValueError("invalid module update")
            updates.append(row(name, module["Version"], update["Version"]))
    if direct:
        raise ValueError("incomplete module data")
    return {"Go 直接依赖": updates}


def web_updates():
    web = ROOT / "web"
    manifest = json.loads((web / "package.json").read_text(encoding="utf-8"))
    groups = {"dependencies": [], "devDependencies": []}
    # pnpm 11 returns 1 both for available updates and for registry failures.
    result = query(["pnpm", "outdated", "--format", "json"], web, (0, 1))
    packages = json.loads(result.stdout)
    if not isinstance(packages, dict) or (result.returncode and not packages):
        raise ValueError("invalid pnpm response")
    for name, package in packages.items():
        group = package["dependencyType"]
        if name not in manifest[group]:
            raise ValueError("unexpected package")
        groups[group].append(row(name, package["current"], package["latest"]))
    return {"pnpm 运行依赖": groups["dependencies"], "pnpm 开发依赖": groups["devDependencies"]}


def main():
    print("## 直接依赖版本更新\n")
    print("仅列出可用版本，未修改依赖。升级前请单独核对兼容性和安全公告。\n")
    failed = False
    for tool, collect in (("Go", go_updates), ("pnpm", web_updates)):
        try:
            groups = collect()
        except (OSError, subprocess.SubprocessError, ValueError, TypeError, LookupError, AttributeError):
            print(f"**{tool} 查询未完成。** 请检查依赖安装、网络配置和返回格式。\n")
            failed = True
            continue
        for title, updates in groups.items():
            print(f"### {title}（{len(updates)} 项可更新）\n")
            if not updates:
                continue
            print("| 依赖 | 当前版本 | 可用版本 |\n|---|---|---|")
            for name, current, latest in sorted(updates)[:LIMIT]:
                print(f"| `{name}` | `{current}` | `{latest}` |")
            print()
            if len(updates) > LIMIT:
                print(f"按名称列出前 {LIMIT} 项，另有 {len(updates) - LIMIT} 项未展示。\n")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
