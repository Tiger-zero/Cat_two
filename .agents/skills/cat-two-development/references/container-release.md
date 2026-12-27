# Cat_two 镜像构建与发布

## 开发与合并前的安全检查

在仓库根目录运行 `bash scripts/check_security.sh`。默认执行两项检查，一项失败时仍会执行另一项。传入 `web` 或 `go` 可单独复测。前端审计生产依赖的高危和严重公告，后端使用与发布相同版本的 govulncheck 检查服务入口 `./cmd/memos` 可达的漏洞。扫描发现问题或因网络、工具错误未完成时，命令返回非零。 [检查脚本](../../../../scripts/check_security.sh)

分支推送、面向 main 的拉取请求和合并队列均运行 [Security checks](../../../../.github/workflows/security-checks.yml)。两项检查并行，覆盖所有文件路径。原仓库在 main 上明确请求发布时，直接由正式容器流程执行两项检查。本地无法连接公告服务时，在开发分支核对同一提交的 `Security (web)` 和 `Security (go)` 结果。是否强制阻止合并取决于 GitHub 分支保护设置。

## 每周依赖检查

每周一北京时间 09:17，GitHub Actions 在默认分支运行 [Security checks](https://github.com/Tiger-zero/Cat_two/actions/workflows/security-checks.yml)。也可在这个工作流中选择 Run workflow 和目标分支立即检查。两种方式都运行常规的两项安全扫描，另行审计包括开发工具在内的前端依赖，核对 SQLite 官方版本，并在运行摘要生成依赖更新表。

在仓库根目录执行 `python3 -B scripts/dependency_report.py` 可复查 Go 直接依赖、前端运行依赖和开发依赖的当前版本与可用版本。先按锁文件安装前端依赖。每类按名称显示前 25 项并注明总数。报告只读，发现新版本不会自动升级或发布。版本查询失败时对应分组标记为未完成，任务失败。高危或严重的前端公告及 Go 可达漏洞会使安全检查失败。SQLite 版本提示独立列在摘要中。 [报告脚本](../../../../scripts/dependency_report.py) · [离线测试](../../../../scripts/dependency_report_test.py)

## 构建和发布镜像

在 GitHub Actions 打开 **Cat_two Container**，选择 `main` 和 `dockerhub` 并运行工作流。Docker Hub 使用仓库 Secrets `DOCKERHUB_USERNAME` 和 `DOCKERHUB_TOKEN`。推送到 `main` 的最新提交消息中包含 `[publish dockerhub]` 时也会触发发布。手动选择 `ghcr` 会将镜像推送到 `ghcr.io/tiger-zero/cat_two`。 [容器工作流](../../../../.github/workflows/cat-two-container.yml)

发布流程核对同一提交的后端、前端和 Proto 检查，数据库验证统一使用 SQLite。按镜像摘要分别在 Linux AMD64 和 ARM64 上使用全新数据卷验证候选镜像，随后用同一镜像和数据卷重建容器。通过后才更新发布标签。Docker Hub 版本从 `0.01` 起递增，提供编号、`latest` 和 `sha-<完整提交 SHA>` 三种标签。GHCR 提供 `latest` 和提交标签。部署时可把 `compose.yaml` 中的 `image` 改为 `docker.io/tiger2896/cat_two:<版本号>` 来固定镜像。 [Docker Hub](https://hub.docker.com/r/tiger2896/cat_two) · [版本编号脚本](../../../../scripts/cat_two_docker_release.py)

2026-11-29 发布的 Docker Hub `0.28` 内置 SQLite 3.54.1。发布时核对 `latest` 与 `0.28` 均对应提交 `701fe0d2c`。 [0.28 发布记录](development-log.md#镜像-028)

发布候选会扫描 Go 服务实际调用的已知漏洞，并检查 Web 生产依赖的高严重度公告。前端静态检查和单元测试与 Chromium 并行执行。Chromium 使用本次提交的生产网页验证登录、草稿恢复和 MCP 连接等流程，成功后上传这份产物供双架构候选使用。构建作业使用固定提交的 Action，双架构候选随镜像生成 SBOM。Docker Hub 写令牌请限定至本项目需要的仓库和操作。 [后端检查](../../../../.github/workflows/backend-tests.yml) · [Web 检查](../../../../.github/workflows/frontend-tests.yml) · [Chromium 检查](../../../../.github/workflows/frontend-browser-tests.yml) · [发布工作流](../../../../.github/workflows/cat-two-container.yml)

## 检查 SQLite 更新

准备发布镜像时，从待发布提交运行 `go run -mod=readonly ./scripts/checksqlite`。命令用项目锁定的驱动查询内存库的 `sqlite_version()`，与 SQLite 官网的稳定版比较。遇到新的主版本或次版本系列，或同系列补丁的官方说明提示安全、数据损坏等重要修复时，在当前发布对话中列出版本、原因和官方链接，建议评估升级。普通补丁只记入检查结果。

Docker Hub 和 GHCR 的正式发布都会在 GitHub Actions 的 `SQLite release advisory` 作业中运行同一命令，结果写入任务摘要，重要更新会产生警告。官网无法访问或版本信息无法解析时，检查会提示人工核对，发布继续。由 GitHub 单独发起的发布可在该次 Actions 运行中查看提醒。需要重新核对时可单独运行 `SQLite Release Check` 工作流。 [发布检查实现](../../../../scripts/checksqlite/main.go) · [SQLite 官方发布记录](https://sqlite.org/changes.html)

## 本地构建

在独立检出目录使用 Node.js `24.22.3` 或更新的 24.x 版本。pnpm 版本见 `web/package.json`。先构建前端，再将静态文件嵌入 Docker 镜像。 [CI 工具链](../../../../.github/actions/setup-web/action.yml)

```sh
(cd web && pnpm install --frozen-lockfile && pnpm release)
docker build -f scripts/Dockerfile \
  --build-arg VERSION="$(bash scripts/release_version.sh development-version)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  -t cat-two:local .
```

把独立测试项目的 `compose.yaml` 中的 `image` 改为 `cat-two:local`，执行 `docker compose up -d`。 [项目 Compose](../../../../compose.yaml)

普通推送按路径选择检查。只改 `web/tests/` 或 Vitest、Biome 配置时运行相应的网页检查。单独修改 SQLite 版本检查工具时，使用本地样本运行该包的测试和静态检查。

普通 AMD64 容器冒烟按整个 `web/` 目录、Web 安装 Action 和根 `.gitignore` 的 Git 对象标识精确复用生产网页。正式发布从当前运行的 Chromium 作业取得产物。普通冒烟与双架构发布各自写入 BuildKit 缓存索引，两者均可读取已有镜像层。本地冒烟在临时目录准备前端产物，Docker 通过只读挂载读取编译输入并离线编译。新增 Go 源码目录或嵌入资源时，同步更新构建上下文清单。 [构建上下文](../../../../.dockerignore) · [Dockerfile](../../../../scripts/Dockerfile)

## 验证发布

在 Actions 确认两种架构的 `Verify the candidate` 和最终 `Promote the tested container digest` 均成功。发布后用 `docker buildx imagetools inspect` 核对编号、`latest` 和对应提交标签当时指向同一索引，并核对平台镜像的 `org.opencontainers.image.revision`。冒烟脚本使用网页的 Connect 登录和会话刷新，创建笔记并上传附件，重建容器后核对笔记、附件字节和回收站恢复。候选镜像的旧 `/api` 路由应返回 HTTP 404。 [冒烟脚本](../../../../scripts/release_smoke_test.sh)

```sh
bash scripts/release_smoke_test.sh \
  --candidate-image cat-two:local \
  --expected-commit "$(git rev-parse HEAD)"
```
