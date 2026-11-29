# Cat_two 镜像构建与发布

## 构建和发布镜像

在 GitHub Actions 打开 **Cat_two Container**，选择 `main` 和 `dockerhub` 并运行工作流。Docker Hub 使用仓库 Secrets `DOCKERHUB_USERNAME` 和 `DOCKERHUB_TOKEN`。推送到 `main` 的最新提交消息中包含 `[publish dockerhub]` 时也会触发发布。手动选择 `ghcr` 会将镜像推送到 `ghcr.io/tiger-zero/cat_two`。 [容器工作流](../../../../.github/workflows/cat-two-container.yml)

发布流程核对同一提交的后端、前端和 Proto 检查，数据库验证统一使用 SQLite。按镜像摘要分别在 Linux AMD64 和 ARM64 上使用全新数据卷验证候选镜像，随后用同一镜像和数据卷重建容器。通过后才更新发布标签。Docker Hub 版本从 `0.01` 起递增，提供编号、`latest` 和 `sha-<完整提交 SHA>` 三种标签。GHCR 提供 `latest` 和提交标签。部署时可把 `compose.yaml` 中的 `image` 改为 `docker.io/tiger2896/cat_two:<版本号>` 来固定镜像。 [Docker Hub](https://hub.docker.com/r/tiger2896/cat_two) · [版本编号脚本](../../../../scripts/cat_two_docker_release.py)

2026-11-29 核对时，Docker Hub 的 `latest` 对应编号 `0.24` 和提交 `2cdd85381`。主页与登录页壁纸已合入 `main` 的 `2a5e408ba`，该提交的容器工作流只运行了常规构建检查。查询后续版本时，以 Docker Hub 标签和发布作业的结果为准。 [0.24 发布记录](development-log.md#镜像-024) · [壁纸提交的工作流](https://github.com/Tiger-zero/Cat_two/actions/runs/46229812668)

发布候选会扫描 Go 服务实际调用的已知漏洞，并检查 Web 生产依赖的高严重度公告。构建作业使用固定提交的 Action，双架构候选随镜像生成 SBOM。Docker Hub 写令牌请限定至本项目需要的仓库和操作。 [后端检查](../../../../.github/workflows/backend-tests.yml) · [Web 检查](../../../../.github/workflows/frontend-tests.yml) · [发布工作流](../../../../.github/workflows/cat-two-container.yml)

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

普通推送会按路径判断构建范围。例如只改 `web/tests/` 或 `web/src/` 下的 README 会跳过镜像构建，和源码放在一起的 Web 单元测试仍匹配 `web/**`。本地冒烟未传入候选镜像时，会在临时目录准备 Docker 上下文和前端产物。跨 runner 可恢复 Go 模块下载层，编译阶段离线运行。

## 验证发布

在 Actions 确认两种架构的 `Verify the candidate` 和最终 `Promote the tested container digest` 均成功。发布后用 `docker buildx imagetools inspect` 核对编号、`latest` 和对应提交标签当时指向同一索引，并核对平台镜像的 `org.opencontainers.image.revision`。冒烟脚本使用网页的 Connect 登录和会话刷新，创建笔记并上传附件，重建容器后核对笔记、附件字节和回收站恢复。候选镜像的旧 `/api` 路由应返回 HTTP 404。 [冒烟脚本](../../../../scripts/release_smoke_test.sh)

```sh
bash scripts/release_smoke_test.sh \
  --candidate-image cat-two:local \
  --expected-commit "$(git rev-parse HEAD)"
```
