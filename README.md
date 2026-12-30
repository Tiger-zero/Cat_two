# <img src="web/public/android-chrome-512x512.png" width="48" height="48" align="absmiddle" alt=""> Cat_two

Cat_two 是面向个人的自托管笔记应用。用网页记录 Markdown 笔记和附件，按创建日期、标签、关键词、图片、附件和链接组合搜索。「今日回顾」每天可选 4、8 或 12 条旧笔记，支持按时间和标签限定范围。回顾卡会说明入选原因。写批注会另存一条关联笔记，可从批注直接查看来源。阅读进度在同一账号的设备间同步。「历史版本」可找回过去 30 天内修改前的正文，保留当前附件和引用。在笔记详情或回顾里点「找相关」，可以按引用、批注和共同标签找回最多 5 条相关笔记。笔记仅限创建者登录后访问。 [产品文档](.agents/skills/cat-two-product-development/references/product-guide.md)

「设置 → 编辑器 → 外观」可统一调整侧栏、编辑器和笔记正文的字号，选择会保存在当前浏览器。编辑时点「＋ → 链接备忘录」可按正文搜索引用目标。候选只显示创建时间和短摘要，带模糊标签的笔记及其批注会从候选中隐藏。

支持通过 MCP 连接 AI 客户端整理笔记，以及用 Telegram 和企业微信收取文本。网页与 MCP 搜索按上海时区的创建日期筛选，查询父标签时一并匹配下级标签。 [连接与收件说明](.agents/skills/cat-two-product-development/references/external-api.md)

## 部署服务端

首次安装时，将本仓库根目录的 `compose.yaml` 保存到装有 Docker Compose 的机器上，在文件所在目录运行以下命令。默认从 Docker Hub 使用 `tiger2896/cat_two:latest`。 [部署配置](compose.yaml) · [镜像版本](https://hub.docker.com/r/tiger2896/cat_two/tags)

```sh
docker compose up -d
```

使用含初始化码功能的版本首次启动空数据卷后，在部署机器上读取一次性初始化码。NAS 用户也可在容器终端执行 `cat /var/opt/memos/setup-token`。

```sh
docker compose exec cat-two cat /var/opt/memos/setup-token
```

在家庭局域网打开 `http://服务器地址:5230`，公网部署请使用 HTTPS。按注册页面提示创建管理员账号，创建成功后初始化码自动失效。使用已发布的 `0.24` 时，请先在受限网络内完成首次注册，该版本直接创建首个账号。已有账号直接登录。Cat_two 使用 SQLite 作为唯一数据库。数据库、笔记和附件保存在 `cat_two_data` 命名卷。 [公网部署](.agents/skills/cat-two-product-development/references/deployment.md#在公网部署) · [安全说明](SECURITY.md)

更新前请停写并备份整个数据卷。若旧版本中曾改名「永不回顾」标签，请在更新后复核旧路径，避免恢复历史正文或回收站笔记时重新出现在回顾中。首次启动会将受支持的单账号数据库（结构 `26.11.12`、`26.11.13`、`26.11.14` 或 `26.12.27`）升级至 `26.12.28`。需要回退时，用升级前的完整快照和对应镜像恢复到独立卷。更早的不兼容数据库请保留旧卷和对应镜像，为新实例另建空卷。同时运行两套时，请为新实例选另一个宿主机端口。可在旧实例导出 ZIP，再在新实例导入并核对结果。 [备份与恢复](.agents/skills/cat-two-product-development/references/deployment.md#备份和升级)

## 在 NAS 上部署

在 NAS 的 Docker 应用中导入同一份 `compose.yaml`。SQLite 数据目录请使用支持文件锁和共享内存的本地文件系统，避免通过 SMB 或 NFS 挂载数据库。新装时可先创建空的 NAS 数据目录，再替换 `cat-two` 服务的挂载。

```yaml
volumes:
  - /volume1/docker/cat2/data-current:/var/opt/memos
```

按目录读写权限设置 `PUID` 和 `PGID`，示例值是 `1000` 和 `10`。重建当前版本容器时沿用原数据挂载。如果要更改已有当前版本实例的 `PUID` 或 `PGID`，请先停止容器，在宿主机上调整原数据目录及其文件的所有权，确保新的 UID/GID 有读写权限。 [部署与维护指南](.agents/skills/cat-two-product-development/references/deployment.md)

## 项目来源与许可

Cat_two 基于 Memos 开发，采用 MIT 许可证。 [Memos](https://github.com/usememos/memos) · [MIT 许可证](LICENSE)
