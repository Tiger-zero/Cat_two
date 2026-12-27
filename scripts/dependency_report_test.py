import io
import json
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

import dependency_report as report


GO = {"Path": "example.org/sdk", "Version": "v1.0.0"}
OTHER = {"Path": "example.org/api", "Version": "v2.0.0"}
MANIFEST = {"Require": [GO, OTHER, {"Path": "example.org/lib", "Indirect": True}]}
MODULES = json.dumps(GO) + "\n" + json.dumps(OTHER)
PACKAGE = {"dependencyType": "dependencies", "current": "1.0.0", "latest": "1.1.0"}


def result(data, status=0):
    text = data if isinstance(data, str) else json.dumps(data)
    return subprocess.CompletedProcess([], status, text, "private diagnostic")


class ReportTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        (self.root / "go.mod").touch()
        (self.root / "go.sum").touch()
        (self.root / "web").mkdir()
        manifest = {"dependencies": {"a": "1", "b": "1"}, "devDependencies": {"@org/tool": "1"}}
        (self.root / "web/package.json").write_text(json.dumps(manifest))

    def report(self, go, web, status):
        output = io.StringIO()
        with (
            patch.object(report, "ROOT", self.root),
            patch.object(subprocess, "run", side_effect=[result("direct"), result(MANIFEST), go, web]) as run,
            redirect_stdout(output),
        ):
            self.assertEqual(report.main(), status)
        self.assertNotIn("private", output.getvalue())
        query = run.call_args_list[2]
        self.assertNotIn("example.org/lib", query.args[0])
        self.assertNotEqual(Path(query.kwargs["cwd"]), self.root)
        return output.getvalue()

    def test_updates_succeed_and_limit_each_group_separately(self):
        update = {**GO, "Update": {"Path": GO["Path"], "Version": "v1.1.0"}}
        packages = {"b": PACKAGE, "a": PACKAGE, "@org/tool": {**PACKAGE, "dependencyType": "devDependencies"}}
        with patch.object(report, "LIMIT", 1):
            text = self.report(result(json.dumps(update) + "\n" + json.dumps(OTHER)), result(packages, 1), 0)
        self.assertIn("`example.org/sdk` | `v1.0.0` | `v1.1.0`", text)
        self.assertIn("`a`", text)
        self.assertNotIn("`b`", text)
        self.assertIn("另有 1 项", text)
        self.assertIn("`@org/tool`", text)

    def test_up_to_date(self):
        text = self.report(result(MODULES), result({}), 0)
        self.assertEqual(text.count("0 项可更新"), 3)

    def test_disabled_go_proxy_cannot_be_reported_as_up_to_date(self):
        with patch.object(subprocess, "run", return_value=result("off\n")), self.assertRaises(ValueError):
            report.go_updates()

    def test_go_failure_retains_web_report(self):
        for go in (result("private", 1), result(GO), result({**GO, "Error": "private"}), result(MODULES + "!")):
            with self.subTest(go=go):
                text = self.report(go, result({}), 1)
                self.assertIn("Go 查询未完成", text)
                self.assertEqual(text.count("0 项可更新"), 2)

    def test_pnpm_errors_and_unsafe_metadata_never_appear_as_updates(self):
        for web in (
            result({}, 1), result("private", 1), result({"error": "private"}, 1),
            result({"a": {**PACKAGE, "latest": "1.2.3` |\n::warning::private"}}, 1),
            result({"a": {**PACKAGE, "current": None}}, 1),
            subprocess.TimeoutExpired("private", 180),
        ):
            with self.subTest(web=web):
                text = self.report(result(MODULES), web, 1)
                self.assertIn("pnpm 查询未完成", text)
                self.assertEqual(text.count("0 项可更新"), 1)


if __name__ == "__main__":
    unittest.main()
