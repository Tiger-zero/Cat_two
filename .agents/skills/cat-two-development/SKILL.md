---
name: cat-two-development
description: Cat_two 整体项目开发指引。用于判断项目定位、确定改动范围、选择验证方式，以及维护仓库文档、NAS 部署、SQLite 架构和 Docker 发布。
---

# Cat_two 项目开发

## 项目定位

Cat_two 是单账户、自托管的个人笔记应用。新实例首次设置时创建一个管理员账户，日常围绕私有笔记的记录、查找、整理和同步展开。桌面 Web 是界面设计与视觉验收目标。Cat_two 使用单账户 SQLite 架构，首次启动可原地升级结构为 `26.11.12`、`26.11.13`、`26.11.14` 和 `26.12.27` 的单账户数据库；不兼容的更早数据库会被拒绝。通过网页登录记录和管理私有笔记。外部自动化走专用 MCP，消息收件支持 Telegram 和企业微信。

项目基于 Memos，按 Cat_two 自身需求演进。参考其他项目之前，先确认场景，再从本仓库的实际入口、API、权限和数据流找可复用的实现。涉及界面、API 或存储的改动沿用户完成任务的完整链路验证。

## 文档入口

| 查阅主题 | 入口 |
| --- | --- |
| 产品功能、笔记与附件的数据流及内容格式、网页接口、MCP 和消息收件 | [产品功能开发 Skill](../cat-two-product-development/SKILL.md) |
| 桌面布局、主题、组件、交互与浏览器验收 | [UI 设计与开发 Skill](../cat-two-ui-development/SKILL.md) |
| 连接已有实例及使用 Codex 整理笔记 | [MCP 使用 Skill](../cat-two-mcp/SKILL.md) |
| 仓库编码约定、启动命令、生成和验证 | [AGENTS.md](../../../AGENTS.md) |
| 安装、NAS 部署、数据备份与升级、两步验证恢复 | [快速部署](../../../README.md#部署服务端) · [部署与运维](../cat-two-product-development/references/deployment.md) |
| 本地构建、镜像发布和验收 | [构建与发布](references/container-release.md) |
| 各阶段改动、测试与镜像发布证据 | [开发复盘](references/development-log.md) |
| 后续方向、优先级和验收标准 | [优化方案](references/optimization-plan.md) |
| 历史审计，核对当前行为时以对应提交和实测为准 | [2026-11-22 代码审计](references/code-audit-2026-11-22.md) |
| 历史设计和 ZIP JSON Schema | [设计归档](references/design/README.md) |

## 开发规范

1. 确认可见需求、目标分支与现有工作区改动。区分源码、运行镜像和部署实例，使用网页 Connect `InstanceService.GetInstanceProfile` 返回的 `version` 和 `commit` 核对部署版本。 [版本检查](../cat-two-product-development/references/external-api.md#凭据和可见性)
2. 按现有层次复用实现。入口从 `cmd` 到 `server`，业务规则放在 `core`，持久化由 `store` 维护，通用工具放在 `internal`。API、数据模型和生成物的修改遵循 [仓库分层](../../../AGENTS.md#repository-layout) 和 [数据库与 Proto 约定](../../../AGENTS.md#database-and-proto-rules)。
3. 回归既有调用与数据。使用隔离实例和临时数据卷验证写入、删除、恢复和重启回读。涉及公网入口、登录或权限时，覆盖匿名、本人、过期或撤销凭据及当前账户的数据归属。检查 HTTPS、可信代理、真实 IP、限流和 SSE。 [部署安全](../cat-two-product-development/references/deployment.md#在公网部署) · [安全说明](../../../SECURITY.md)
4. 保持文档和实现同步。用户可见行为、格式及接口更新到产品功能 Skill，布局、交互和设计规范更新到 UI Skill。架构、交付或开发流程更新到本 Skill，细节由相应参考文档维护。

[存储驱动](../../../store/driver.go) 按笔记、附件、版本、回顾、账号和设置等职责组合。SQLite 实现和连接生命周期保持统一。业务调用方只依赖所需方法，例如 [DailyStore](../../../core/review/daily.go) 和 [RelatedMemoReader](../../../store/memo_related.go)。内部统计和关联计算按需读取元数据，避免打开 Markdown 文件。

## 验证

数据库兼容性和数据库测试仅验证 SQLite。后端和存储改动先运行受影响的包或用例，涉及共享逻辑时扩大验证范围。

| 改动 | 验证方式 |
| --- | --- |
| 服务端、鉴权或数据流 | 先运行受影响的包或用 `-run` 定向验证，按改动补 HTTP、Connect 或 MCP 验收。并发和生命周期改动使用 `-race`。 |
| 存储或架构 | 先运行相关的 SQLite 用例。共享存储或架构改动扩到 `go test ./store/...`，覆盖新装、重启回读和不兼容库拒绝。 [存储测试](../../../store/test/README.md) |
| 桌面网页 | 按改动范围运行 `pnpm lint`、`pnpm test` 和生产构建，在浏览器核对相关流程。 [UI 验收](../cat-two-ui-development/SKILL.md) |
| Proto 和生成物 | 运行仓库规定的 `buf generate`、`buf lint` 和格式检查，核对 Go 和 TypeScript 绑定及 MCP 使用的内部 OpenAPI 输出。 [验证命令](../../../AGENTS.md#commands) |
| 文档 | 运行 `git diff --check`，迁移时核对本地链接、章节锚点和文档覆盖。 |

云环境激活工具后，每次开发开始时运行一次 `cat-two-doctor`。按任务核对会话中可调用的 MCP 工具及技能资源。代码、依赖和 CI 改动推送前运行 `bash scripts/check_security.sh`。遇到网络阻断时，先确认开发分支同一提交的两项在线扫描通过，再同步到 `main`。 [安全预检](references/container-release.md#开发与合并前的安全检查)

发布前，同一提交须通过完整的 CI 检查、生产构建及 SQLite 容器的新装和重建验证。跨端行为按各功能的验收说明复测，例如导入导出时核对正文、附件、标签与引用。 [测试命令](../../../AGENTS.md#verification-policy) · [产品功能开发](../cat-two-product-development/SKILL.md)

## 部署、镜像和交付

- 用统一的 `compose.yaml` 验证默认命名卷、NAS 目录绑定、运行身份、`/healthz` 和重建后的笔记及附件。从 `0.17`、`0.18` 升级时复用原卷；更早的不兼容数据库保留原卷，通过独立卷安装当前版本。 [备份与升级](../cat-two-product-development/references/deployment.md#备份和升级) · [Compose](../../../compose.yaml)
- 在对话中准备发布镜像时，从待发布提交运行 `go run -mod=readonly ./scripts/checksqlite`。如发现 SQLite 重大更新，在当前对话中告知内置版本、上游稳定版本、推荐原因和官方说明。检查未完成时说明原因。GitHub 镜像发布检查也会记录这一结果。 [SQLite 发布检查](references/container-release.md#检查-sqlite-更新)
- 日常修改验证后同步到 `main`，允许直接推送。普通提交按路径运行 CI 与容器检查。镜像发布使用 Cat_two Container 工作流。 [构建与发布](references/container-release.md)
- Docker Hub 版本号按 `0.01` 递增，核对编号、`latest`、`sha-<完整提交 SHA>`，以及 AMD64、ARM64 两种平台。分别以 Git、Actions、注册表和 NAS 实例核实源码、构建、发布及部署状态。 [版本编号](../../../scripts/cat_two_docker_release.py) · [发布复盘](references/development-log.md)
- 冒烟脚本在独立数据卷覆盖 Cat_two 新装、容器重建和数据回读。 [冒烟脚本](../../../scripts/release_smoke_test.sh)

## 开发记录

每次修改代码、配置、文档或 Skill，交付前在本节追加上海时间、改动和验证简记。阶段复盘时将较长说明、测试证据、提交与发布链接归入 [开发复盘](references/development-log.md)。 [历次简记](references/development-log.md#历次开发简记)

- **2026-11-22 17:17**　将开发文档拆为项目开发、产品功能开发和 UI 设计开发三份 Skill。功能与接口参考迁入产品 Skill，界面设计和前端约定迁入 UI Skill，旧开发简记归入复盘。合并 `docs` 索引并移除旧目录，更新仓库入口和 MCP 格式引用。核对本地链接、章节锚点及 Skill 元数据。 [产品开发](../cat-two-product-development/SKILL.md) · [UI 开发](../cat-two-ui-development/SKILL.md)
- **2026-11-22 17:29**　发布 Docker Hub `0.10`，核对编号、`latest` 和提交标签及两种平台。正式 AMD64 镜像通过新装、重建、从 `0.09` 升级和浏览器集成验收。 [发布复盘](references/development-log.md#镜像-010)
- **2026-11-22 17:50**　企业微信支持在通知设置保存带端口的公网回调地址。裸域名默认使用 HTTPS，保留已填写的 HTTP 或 HTTPS 协议与端口。服务端提供规范化地址，局域网地址不再用于复制。SQLite 竞态测试、23 项前端专项测试和生产构建通过，本地 Chromium 与容器验证重启保留、官方格式的签名 GET 验证和 POST 收件。 [配置说明](../cat-two-product-development/references/deployment.md#企业微信自建应用) · [官方回调规范](https://developer.work.weixin.qq.com/document/path/90930)
- **2026-11-22 17:58**　发布 Docker Hub `0.11`，核对编号、`latest` 和提交标签在 AMD64 与 ARM64 的一致性。正式 AMD64 镜像通过新装、重建与从 `0.10` 升级验证，Chromium 复测公网回调设置和企业微信模拟回调。 [发布复盘](references/development-log.md#镜像-011)
- **2026-11-22 18:13**　编辑器增加插入标签入口，侧栏按名称排列，搜索增加「无标签」。标签分支可重命名、仅移除标签或将关联笔记移入回收站。Web、REST 和 MCP 统一分支匹配与计数口径，MCP 增加 `hasTags`。全量 SQLite 存储、API 和 MCP 相关竞态测试、1390 项前端测试及生产构建通过。以本地容器和 Chromium 验证插入、筛选、分支移动、删除和恢复。 [标签说明](../cat-two-product-development/SKILL.md#标签) · [接口](../cat-two-product-development/references/external-api.md#统计和标签)
- **2026-11-22 18:34**　调研 flomo 和开源笔记项目，制定 Cat_two 浅色、深色主题。重排侧栏、笔记、编辑器、搜索和设置。桌面侧栏默认 320px，放宽统计、日历和标签的间距，既有自定义宽度可双击手柄复位。增加主题对比度验证，并用桌面 Chromium、生产构建及隔离 SQLite 容器验证。 [桌面设计与配色](../cat-two-ui-development/references/desktop-visual-design.md)
- **2026-11-22 18:44**　发布 Docker Hub `0.12`，核对编号、`latest`、提交标签及 AMD64 和 ARM64 镜像配置。1431 项前端测试通过，正式 AMD64 镜像通过新装、重建、从 `0.11` 升级及桌面 Chromium 验收。 [发布复盘](references/development-log.md#镜像-012)
- **2026-11-22 20:01**　根据确认的预览将浅色、深色的正文和辅助文字设为纯黑、纯白，沿用原画布配色。72 项主题测试和前端生产构建通过，Chromium 核对标题、正文、侧栏统计及背景色。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-22 20:06**　浅色和深色的笔记阅读区默认标签使用确认的 `#5783F7`，深色画布改为 `#121212`。主题、阅读器和编辑器测试与生产构建通过。Chromium 核对两种模式的画布、标签字色和底色，以及自定义标签、编辑器和纸张主题。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-22 20:37**　网页会话在 45 分钟没有编辑笔记时到期。SQLite 持久化最近编辑时间，浏览、同步和令牌轮换沿用原期限。SQLite 鉴权相关竞态测试、1442 项前端测试、生产构建及 Docker 新装和从 `0.12` 升级测试通过。Chromium 验证两标签页一起退出、重新登录恢复草稿，以及第 44 分钟的续期和刷新沿用原期限。 [会话说明](../cat-two-product-development/references/deployment.md#两步验证)
- **2026-11-22 21:06**　共享 Web 安装升级到 `pnpm/action-setup@v6.1.1`，构建以 `24.22.3` 为最低版本，并跟进后续 Node.js 24.x 更新。Proto 检查改用 `bufbuild/buf-action@v1.7.0` 安装 CLI，执行 lint 和格式检查。以 Node.js `24.22.3` 实测安装步骤和锁文件安装，1442 项前端测试、生产构建、Buf 检查及 `actionlint` 均通过。 [Web 安装](../../../.github/actions/setup-web/action.yml) · [Node.js 安全公告](https://nodejs.org/en/blog/vulnerability/november-2026-security-releases)
- **2026-11-22 21:24**　深色侧栏、搜索按钮、编辑器、笔记卡片及设置面板统一用 `#121212`。Chromium 核对实际像素和三种主题，日历与设置分组采用实色填充。前端静态检查、113 项相关测试和生产构建通过。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-22 21:31**　发布 Docker Hub `0.14`，正式 AMD64 镜像通过从 `0.13` 升级和三种主题的 Chromium 验收。公开 README 集中介绍项目与部署，产品及运维细节转入 `.agents`，项目来源写为 Memos。Compose 默认值及迁移后的文档链接已通过检查。 [发布复盘](references/development-log.md#镜像-014) · [产品文档](../cat-two-product-development/references/product-guide.md)
- **2026-11-22 21:56**　浅色桌面首页的侧栏、账号面板、日历、输入框和笔记卡片改用 `#FFFFFF`。前端静态检查、134 项相关测试和生产构建通过。实际构建的 Chromium 截图与确认预览像素一致，同时核对了回收站侧栏、设置、深色与纸张主题。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-22 22:00**　设置导航复用标签选中行的底色、文字和图标样式。静态检查、100 项相关测试和生产构建通过。Chromium 验证浅色、深色和纸张模式的配色及鼠标、键盘切换。 [设置导航](../../../web/src/components/Settings/SettingsContent.tsx)
- **2026-11-22 22:07**　发布 Docker Hub `0.15`，核对编号、`latest`、提交标签和 AMD64、ARM64 两种平台。1444 项前端测试通过，正式 AMD64 镜像通过新装、重建、从 `0.14` 升级及 Chromium 验收。 [发布复盘](references/development-log.md#镜像-015)
- **2026-11-23 21:15**　公开 README 在项目标题旁显示小猫图标，复用仓库内的应用图标。 [README](../../../README.md)
- **2026-11-23 22:55**　按确认预览调整浅色首页画布、桌面侧栏与日历配色。生产构建、静态检查和 151 项相关测试通过，Chromium 核对画布、面板与日期的实际颜色及按日筛选。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-23 23:11**　MCP 或 PAT 创建的笔记自动添加 `#MCP连接`。保存时识别正文中的真实标签，幂等重试沿用原请求。Go 静态检查、相关服务端及 Markdown 竞态测试通过，覆盖真实 MCP、REST 和 Connect 入口。 [外部 API](../cat-two-product-development/references/external-api.md#令牌创建笔记)
- **2026-11-23 23:17**　发布 Docker Hub `0.16`，核对编号、`latest`、提交标签和 AMD64、ARM64 两种平台。前后端 CI 通过，正式 AMD64 镜像通过新装、重建、从 `0.15` 升级以及配色与 MCP、PAT 标签的验收。 [发布复盘](references/development-log.md#镜像-016)
- **2026-11-24 21:45**　按确认稿更新浅色首页的纯白画布、侧栏间距和日历色块，当前日期用细描边标记。默认头像复用 Cat_two 小猫图标，已上传的头像优先显示。1448 项前端测试、静态检查和生产构建通过，Chromium 核对配色、头像、日期提示、鼠标和键盘筛选及窄屏布局。 [桌面设计与配色](../cat-two-ui-development/references/desktop-visual-design.md)
- **2026-11-24 21:48**　移除浅色桌面首页日历色块在鼠标悬停和键盘聚焦时的日期提示。色块继续支持按日筛选，辅助技术可读取完整日期。26 项日历测试、静态检查和前端生产构建通过，Chromium 验证浅色和深色的提示行为及鼠标、键盘筛选。 [日历色块](../../../web/src/components/ActivityCalendar/CalendarCell.tsx)
- **2026-11-24 22:29**　按云端审计收紧个人令牌管理，统一改密与会话撤销的事务，修复草稿、任务勾选、缓存和回收站隐私显示。SQLite 启动增加实例锁，提供离线 Markdown 检查与修复，附件清理采用持久重试，MCP 分页限制正文大小。镜像发布等待同提交检查，按摘要验收后推广标签，固定 Proto 生成器并恢复历史文档。Go 全仓、三种兼容数据库定向测试、1458 项前端测试及 Chromium 通过。本地 AMD64 候选通过新装、重建、从 `0.16` 升级、附件和回收站恢复及离线正文修复。 [发布流程](references/container-release.md) · [部署与恢复](../cat-two-product-development/references/deployment.md) · [接口](../cat-two-product-development/references/external-api.md)
- **2026-11-24 22:43**　移除 MySQL、MariaDB 和 PostgreSQL 的驱动、迁移、查询方言及兼容测试。数据库兼容性和测试只覆盖 SQLite，日常先验证受影响的功能。Go 全仓测试、SQLite 迁移与并发专项测试、Proto 和 Compose 检查通过。隔离实例验证了新装、按标签查询，以及重启后读取笔记和附件。 [验证策略](#验证) · [发布流程](references/container-release.md)
- **2026-11-24 23:35**　批量待办复用修订冲突保护。侧栏、编辑器和引导共享本人每日统计，1 万条笔记样本的未压缩响应从两次共 960,560 B 降至一次 1,605 B。删除孤立语音依赖、多人空间和旧归属、SSO、出站 Webhook 及 S3 附件迁移。SQLite 继续保护作者、笔记和本地附件。MCP 启动只解析已发布工具，Web 测试和文档改动跳过镜像构建，本地冒烟隔离前端产物，Go 依赖可跨 runner 缓存并离线编译。 [产品接口](../cat-two-product-development/references/external-api.md) · [升级说明](../cat-two-product-development/references/deployment.md#备份和升级) · [构建与验证](references/container-release.md)
- **2026-11-24 23:57**　外部笔记工具统一使用 MCP 专用令牌，退役通用 REST 和 PAT。网页通过登录会话与 MCP 共用笔记服务和修订检查。首次安装创建唯一管理员，启动时检查 SQLite 结构，误挂不兼容旧库会停止启动。 [连接和权限](../cat-two-product-development/references/external-api.md) · [部署与数据目录](../cat-two-product-development/references/deployment.md#备份和升级)
- **2026-11-25 00:25**　发布 Docker Hub `0.17`，验证 AMD64、ARM64 新装和同卷重建，核对编号、`latest` 和提交标签的镜像摘要。 [发布记录](references/development-log.md#镜像-017)
- **2026-11-25 22:08**　浅色主题的页面画布统一使用纯白色。Chromium 验证首页和回收站在桌面、窄屏与跟随系统浅色时均为 `RGB(255, 255, 255)`，并核对了深色和纸张主题。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-25 22:12**　浅色回收站的空状态、加载失败提示框和已删除笔记卡片复用首页的纯白画布色。主题、页面布局和回收站的 85 项定向测试、前端静态检查及生产构建通过。 [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-25 22:15**　浅色首页已保存笔记卡片的默认外边框改为 1px 纯黑色，单列和多列共用此样式。119 项定向测试、前端静态检查及生产构建通过。 [桌面配色](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-25 22:22**　深色桌面首页及其回收站沿用浅色侧栏的间距、默认宽度和无边框布局。日历用 `#3D3D3D` 标出无笔记日期，有记录的日期按数量显示绿色。191 项定向测试、前端静态检查与生产构建通过。 [桌面布局与配色](../cat-two-ui-development/references/desktop-visual-design.md)
- **2026-11-25 22:35**　发布 Docker Hub `0.18`，核对三个标签的摘要及 AMD64、ARM64 镜像的源码提交。 [发布记录](references/development-log.md#镜像-018)
- **2026-11-25 22:52**　移除笔记归档，主页搜索统一查询回收站以外的笔记。全量 Go 测试、1365 项前端测试和生产构建通过。在独立 Docker 数据卷验证从 `0.18` 升级、重启和恢复，并用 Chromium 核对关键词、表达式和无标签搜索。 [主页搜索与回收站](../cat-two-product-development/references/product-guide.md#网页里的功能)
- **2026-11-25 23:02**　浅色和深色桌面侧栏隐藏滚动条，保留独立滚动。默认可双击某张笔记卡片的正文或框内留白，就地编辑该笔记。1372 项前端测试、静态检查和生产构建通过。Chromium 验证了双主题滚动、单列与双列编辑、保存后回读及取消。 [桌面交互](../cat-two-ui-development/SKILL.md#笔记列表与编辑器)
- **2026-11-25 23:22**　发布 Docker Hub `0.19`，核对三个标签的摘要、AMD64 和 ARM64 镜像的源码提交，以及从正式 `0.18` 同卷升级后的搜索、附件与回收站。 [发布记录](references/development-log.md#镜像-019)
- **2026-11-26 00:04**　网页笔记首次成功保存时由 SQLite 记录创建时间。卡片正文与右上菜单同排，右下角按上海时区显示创建日期和分钟。1360 项前端测试通过。Chromium 验证了从旧草稿恢复后跨日保存、编辑与排序后的时间显示，以及深浅主题和窄屏布局。 [笔记时间](../cat-two-product-development/references/product-guide.md#网页里的功能) · [卡片布局](../cat-two-ui-development/SKILL.md#笔记列表与编辑器)
- **2026-11-26 00:10**　移除系统设置的自定义 CSS 编辑器、网页样式注入和实例设置字段。每周起始日在基础设置内保存。设置及主题的 87 项前端测试、SQLite 与 Connect 定向测试、协议生成检查和前端生产构建通过。 [系统设置](../../../web/src/components/Settings/InstanceSection.tsx) · [协议变更](../../../proto/api/CHANGELOG.md)
- **2026-11-26 00:19**　核对 Docker Hub `0.20`、`latest` 和提交标签指向相同镜像索引，两种架构的镜像均对应此次发布提交。 [发布记录](references/development-log.md#镜像-020)
- **2026-11-26 22:20**　修复桌面首页首次滚动时标题和新笔记输入框上移 20px 的问题。Chromium 在浅色单列、深色双列及聚焦输入时滚到第 48 条笔记再回顶，输入框上沿偏移均为 0px。1360 项前端测试、静态检查与生产构建通过。 [首页吸顶布局](../cat-two-ui-development/SKILL.md#笔记列表与编辑器)
- **2026-11-26 22:32**　发布首页输入框滚动修复镜像 `0.21`，核对 Docker Hub 三个标签的摘要及两种架构的源码提交。 [发布记录](references/development-log.md#镜像-021)
- **2026-11-29 09:10**　浅色设置窗口的标题栏、左侧导航与内容区统一使用首页的纯白画布色。133 项设置、主题及布局测试，前端静态检查和生产构建均通过。 [桌面配色](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-29 09:21**　网络设置支持明文输入代理地址，保存后回显协议、主机和端口。Chromium 核对了旧配置回显、整页刷新和启停代理，管理员接口测试核对了凭据保护与重启读回。20 项前端定向测试、静态检查及生产构建通过。 [网络设置](../cat-two-product-development/references/deployment.md#telegram-网络代理)
- **2026-11-29 09:29**　发布设置界面与代理地址更新 `0.22`，验证 Docker Hub 三个标签摘要一致，AMD64 与 ARM64 镜像均对应此次发布提交。 [发布记录](references/development-log.md#镜像-022)
- **2026-11-29 09:45**　已保存的笔记支持批注，保存时继承来源标签并记录关联。蓝色箭头可回看同标签笔记，原卡片上的批注数可打开直接批注。真实 Chromium 在浅色、深色及窄屏验证了连续写两条批注、刷新回读、切换范围与即时退出后的草稿恢复。SQLite 验证了独立回收与恢复，ZIP 往返验证了来源关联。 [产品说明](../cat-two-product-development/references/product-guide.md#用批注持续记录一个目标)
- **2026-11-29 09:55**　发布支持笔记批注与标签回看的 Docker Hub 镜像 `0.23`。核对三个标签及两种架构的源码提交，AMD64 和 ARM64 均通过 SQLite 新装和同卷重建验证。 [发布记录](references/development-log.md#镜像-023)
- **2026-11-29 10:59**　浅色笔记操作菜单、复制子菜单、批注弹窗和输入区统一使用纯白画布。Chromium 实测四处均为 `#FFFFFF`，并核对深色与纸张主题。102 项相关测试、前端静态检查和生产构建通过。 [桌面配色](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-29 12:57**　笔记输入工具栏可直接创建待办清单，也可将已有段落转换为待办。Chromium 验证了富文本、Markdown 及手机宽度下连续输入、保存、勾选和刷新回读。1377 项前端测试、静态检查和生产构建通过。 [笔记输入](../cat-two-product-development/references/product-guide.md#网页里的功能)
- **2026-11-29 13:04**　富文本与阅读卡片共用待办样式。勾选后正文显示删除线，勾选框与首行居中。Chromium 验证了深浅主题下勾选、取消、刷新和嵌套待办的独立显示。1377 项前端测试和生产构建通过。 [待办清单](../cat-two-product-development/references/product-guide.md#网页里的功能)
- **2026-11-29 13:14**　发布待办清单与浅色笔记菜单更新 `0.24`。核对三个标签及两种架构的源码提交，验证了正式镜像的待办输入、勾选和容器重启后回读。 [发布记录](references/development-log.md#镜像-024)
- **2026-11-29 13:34**　外观设置支持账户主页壁纸、不透明度、浅深色预览及实例登录页必应壁纸开关。设置边框使用中性灰色。在隔离实例验证桌面、手机、重启回读、断网使用缓存及到期后联网换图。Go 全量测试、壁纸竞态测试、1388 项前端测试和生产构建通过。 [外观设置](../cat-two-product-development/references/product-guide.md#设置主页和登录页壁纸)
- **2026-11-29 13:48**　核对单账户 SQLite 的产品与界面入口、MCP 工具、备份恢复和公网部署，修订项目及插件 Skill。用独立实例验证 JPEG 的 ZIP 往返结果，并核对 Docker Hub 双架构 `0.24` 与壁纸源码提交。 [部署与备份](../cat-two-product-development/references/deployment.md#备份和升级) · [发布核对](references/container-release.md)
- **2026-11-29 14:13**　空卷注册增加部署主机初始化码，改密及高权限 MCP 令牌签发增加身份复核。修复永久删除后的文件回收、ZIP 原样恢复、复杂待办、敏感预览、代理清除及 Telegram 回执重试。实测 `0.24` 同卷升级后可登录、读回原笔记和附件、继续处理旧清理任务，两个独立实例的 JPEG 往返摘要一致。Chromium 验证了首次注册、回收再恢复、ZIP 导入导出，以及签发和撤销永久只读 MCP 令牌。同步修订部署、协议与镜像发布说明。 [部署与升级](../cat-two-product-development/references/deployment.md#备份和升级) · [凭据](../cat-two-product-development/references/external-api.md#凭据和可见性) · [构建与发布](references/container-release.md)
- **2026-11-29 15:02**　修正镜像发布的浏览器测试时序。确认服务端删除 MCP 令牌返回 HTTP 204 后，立即使用原令牌请求并核对 HTTP 401，再检查设置列表。Chromium 全流程和前端静态检查通过。 [浏览器测试](../../../web/tests/browser/app-smoke.spec.ts)
- **2026-11-29 15:09**　发布壁纸和审计修复镜像 `0.25`。已核对三个 Docker Hub 标签、两种架构的构建来源和软件物料清单。两种架构均通过 SQLite 新装与同卷重建，正式 AMD64 镜像通过从 `0.24` 同卷升级后的笔记和附件回读。 [发布记录](references/development-log.md#镜像-025)
- **2026-11-29 18:02**　浅色首页已保存笔记使用 1px 淡灰色边框（`#D6D6D6`）。桌面侧栏及日历使用不透明的主题底色，外观设置缩略图同步显示。Chromium 在壁纸不透明度为 0%、45% 和 100% 时，实测侧栏和日历在浅色下均为 `#FFFFFF`、深色下均为 `#121212`。 [桌面配色](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-11-29 18:05**　根据标注将侧栏的实色区域收窄到月份标题和日期网格。Chromium 在 0%、45% 和 100% 三档壁纸下验证，账号、统计及标签区随壁纸变化，日历在浅色下始终为 `#FFFFFF`、深色下为 `#121212`。浅色已保存笔记保持 1px `#D6D6D6` 边框。 [壁纸说明](../cat-two-product-development/references/product-guide.md#设置主页和登录页壁纸)
- **2026-11-29 18:16**　发布 Docker Hub `0.26`。核对三个镜像标签和双架构构建来源，验证正式 AMD64 镜像从 `0.25` 同卷升级后的登录、笔记和附件回读。 [发布记录](references/development-log.md#镜像-026)
- **2026-11-29 18:21**　将 SQLite 引擎从 3.53.3 升至 3.54.1，Go 驱动更新为 `modernc.org/sqlite v1.63.0`。使用锁定的驱动执行 `sqlite_version()` 和 `sqlite_source_id()`，版本和源码标识均与官方发布一致。全量 Go 测试和构建通过。 [SQLite 发布记录](https://sqlite.org/releaselog/3_54_1.html) · [部署与升级](../cat-two-product-development/references/deployment.md#备份和升级)
- **2026-11-29 18:31**　发布 Docker Hub `0.27`。核对三个标签和双平台软件物料清单，正式 AMD64 应用查询返回 SQLite 3.54.1，复用 `0.26` 数据卷通过读写、附件和重启验证。 [发布记录](references/development-log.md#镜像-027)
- **2026-11-29 18:32**　镜像发布增加 SQLite 上游稳定版核对，在当前发布对话和 GitHub Actions 中提醒新系列及值得关注的修复。已核对真实官网的 3.54.1 和历史补丁，使用模拟响应验证常规补丁、重要补丁、页面异常和离线处理。 [检查说明](references/container-release.md#检查-sqlite-更新)
- **2026-11-29 18:46**　根据 0.26 和 0.27 的发布记录，将前端单测与生产网页的 Chromium 验证并行。后端三个测试作业覆盖全部 Go 包；SQLite 版本工具单独变更时按包验证。普通容器冒烟按 Web 输入复用产物，独立写入 AMD64 缓存；正式镜像使用本次浏览器验证过的网页。 [构建与发布](references/container-release.md)
- **2026-11-29 18:56**　同一提交在 GitHub 的 AMD64 容器检查首次用时 100 秒，复跑命中网页和镜像缓存后用时 32 秒。根据 Chromium 日志将系统依赖安装改为按需执行，启动浏览器并核对中文字体。 [容器实测](https://github.com/Tiger-zero/Cat_two/actions/runs/46254164096) · [浏览器检查](../../../.github/workflows/frontend-browser-tests.yml)
- **2026-11-29 19:13**　Docker Hub 发布 `0.28`，正式双架构流程用时 5 分 58 秒。核对三个标签、两个平台的镜像来源和 SQLite 版本，在独立卷验证了 `0.27` 升级及重启后的笔记和附件。 [发布记录](references/development-log.md#镜像-028)
- **2026-12-27 20:36**　侧栏日历支持近十周和单月两种视图。浅绿表示当天有笔记，灰白表示没有。点击同一天可取消筛选。Chromium 在隔离实例核对了三种主题、窄屏、键盘翻月、跨日、筛选、保存、移入回收站与恢复后的颜色。1382 项前端测试、静态检查和生产构建通过。 [日历交互](../cat-two-product-development/references/product-guide.md#网页里的功能) · [配色表](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-12-27 21:17**　日历按上海时区的创建日统计和筛选，切换排序或刷新后保留日期范围。叠加筛选无结果时可查看当天全部笔记。悬停与键盘提示移到月份下方，桌面侧栏最窄 272px，日期点击区域至少 24px。静态检查、1393 项前端测试、生产构建、Chromium 应用冒烟和 63 项日历浏览器检查通过。 [日历交互](../cat-two-product-development/references/product-guide.md#网页里的功能) · [主题](../cat-two-ui-development/references/desktop-visual-design.md#cat_two-主题)
- **2026-12-27 21:25**　修复阻止镜像发布的前后端安全公告。构建镜像与模块使用 Go 1.27.5，更新 x/net 及其必需依赖。前端更新 Vite、React Router 和 DOMPurify。生产依赖审计无已知公告，使用 Go 官方漏洞库快照复测后可达告警从 6 项降为 0 项。模块校验、前端静态检查、207 项相关测试、生产构建和 Chromium 冒烟通过。 [构建与发布](references/container-release.md)
- **2026-12-27 21:47**　云环境自检覆盖项目技能文件、Go、Node、pnpm、浏览器与安全工具。增加开发安全预检，在分支推送、拉取请求和合并队列分别检查 Web 生产依赖与 Go 可达漏洞。actionlint、9 项本地命令场景和 Web 审计通过。当前云环境无法连接 Go 漏洞库，检查按预期返回失败，需以同一提交的在线扫描核验。 [安全预检](references/container-release.md#开发与合并前的安全检查)
- **2026-12-27 21:59**　云端接入 Thinkflow 设计资源校验与恢复、Chrome DevTools MCP 隔离测试。Security checks 新增每周一北京时间 09:17 和手动依赖报告、开发依赖审计与 SQLite 提示。修复 jsdom 的间接依赖 parse5 高危公告。actionlint、5 项报告测试、本地 Go 可达扫描及前端全依赖审计通过，报告未改动依赖清单和锁文件。 [每周检查](references/container-release.md#每周依赖检查)
- **2026-12-27 22:34**　S1 新增只读回顾选卡。复用作者权限和顶层笔记条件，仅查询标识、创建时间、标签及批注来源。按上海日和近七日历史稳定选出最多 8 条，来源或隐私无法核验时排除。无新增表、接口或首页入口。隔离备份在原生程序和同提交离线测试镜像中恢复并重启通过。三主题日历、61 项前端测试、Go 全仓测试和构建、选卡竞态检查、静态检查与安全预检通过。 [选卡约定](../cat-two-product-development/SKILL.md#今日回顾)
- **2026-12-28 20:30**　S2 上线前验证了「今日回顾」。上海日首次打开时固定最多 8 条旧笔记，已读、跳过与续读跨端同步，回收或转为敏感的卡片当日作废。SQLite 结构升级至 `26.12.27`。空库、三个历史版本和快照回退演练通过。Chromium 双会话验证了重启续读、离线回收后恢复、外链隔离和会话撤销。Go 全仓测试、竞态检查、协议校验、静态检查、1405 项前端测试、生产构建和安全预检通过。 [回顾规则](../cat-two-product-development/SKILL.md#今日回顾) · [升级说明](../cat-two-product-development/references/deployment.md#备份和升级)
- **2026-12-28 20:59**　S3 上线前验证回顾规则和独立批注。沿用账户设置、编辑器、附件草稿和幂等创建。普通规则支持预约及撤销，永不回顾立即生效。实测双窗版本冲突、4/8 变 3/7、创建丢响应后核对原请求、进度单独补交、离线带图草稿及跨日找回。Go 测试与竞态检查、前端 1,423 项测试、生产构建、Proto 再生成、依赖安全扫描和 SQLite 隔离升级回退通过。结构版本仍为 `26.12.27`。
- **2026-12-28 21:36**　S4 复用列表查询，按上海创建日期、媒体和标签分组筛选。保留旧链接交集和浏览器历史，标签改名、合并或删除后同步当前条件。Chromium 验证了媒体交集、日期边界、异常链接、三种主题及键盘操作。1,445 项前端测试、生产构建、Go 全量测试、筛选竞态检查及安全预检通过。沿用现有接口及数据库结构。 [组合筛选和链接示例](../cat-two-product-development/references/external-api.md#网页组合筛选)
- **2026-12-28 22:16**　S5-01 / 02 为网页、MCP、覆盖导入及标签改名统一保留 30 天旧正文。SQLite 升至 `26.12.28`。历史版本按需读取，恢复沿用现有修订检查。实测草稿拦截、旧图仅复制、跨端冲突和 A → B → A 后可查 B。升级回退、Go 全量测试、API 竞态检查、1,453 项前端测试、生产构建、Chromium 冒烟和安全预检通过。 [升级说明](../cat-two-product-development/references/deployment.md#备份和升级)
- **2026-12-28 22:27**　S5-03 在笔记详情和今日回顾共用「找相关」。先核验来源和隐私，按引用、批注及共同叶标签排序，最多读取 5 条摘要。SQL 预筛排除只共享父标签的记录。实测跨端模糊时同步隐藏正文、历史和候选，注销后旧会话失效。Go 全量与竞态测试、1,461 项前端测试、生产构建、Chromium 冒烟和安全预检通过。沿用 26.12.28 结构。 [关联规则](../cat-two-product-development/SKILL.md#找相关)
- **2026-12-29 20:44**　S1–S5 审查 P1 修复。标签改名保留原隐私路径，回顾批注先持久化请求并支持冲突核对，历史恢复复查本地图片，SQLite 在升级前后校验回顾表与唯一键。沿用 26.12.28 结构。Go 全量、服务端与回顾竞态、1,464 项网页测试、生产构建、安全检查及 Chromium 冒烟通过。双页带图草稿重试仅产生一张批注，跨端改动后结束核对保留草稿且不写进度。
- **2026-12-29 21:12**　完成 S1–S5 审查的 7 项 P2。统一单日筛选，区分详情返回和列表筛选。回顾显示入选原因并可查看批注来源，恢复前台时按顺序核验，保留相关弹窗选项。合并草稿检查、同组标签查询和并发选卡，分批核验共同标签候选。5 万条笔记下连续 20 天每天 4 路首开，扫描从 80 次降到 20 次，卡片及顺序一致。Go 全量、服务端与回顾等竞态测试、Proto 核对、1,476 项前端测试、生产构建、安全预检及 Chromium 冒烟通过。沿用 26.12.28 结构。
- **2026-12-29 21:46**　G1 按需查询概览、附件用量与标签规则，跨分支按笔记去重。1 万篇合成笔记下对照 5 轮，概览中位耗时从 579 ms 降至 79 ms，20 条规则从 20 次串行请求合为 1 次，计数一致。G2 网页与 MCP 共用 Go 搜索逻辑，保留原始 CEL、旧链接及工具参数。验证上海日期边界、历史导航、组合查询与超长提示。Go 全量与相关包竞态、Proto 核对、1,473 项前端测试、生产构建、Chromium 冒烟和安全预检通过。沿用 26.12.28 结构。 [组合筛选](../cat-two-product-development/references/external-api.md#网页组合筛选) · [统计和标签](../cat-two-product-development/references/external-api.md#统计和标签)
- **2026-12-29 22:11**　内置 SQLite 从 3.54.1 升至 3.55.0。原驱动 v1.64.0 尚未包含新版引擎，改用纯 Go 驱动 github.com/ncruces/go-sqlite3 v0.39.1，保持 WAL 全同步与 26.12.28 结构。Go 全量、存储和服务端等竞态检查、静态分析、安全扫描、Chromium 冒烟、Linux AMD64 和 ARM64 无 CGO 编译通过。AMD64 隔离副本验证了旧库升级、写入和重启、备份恢复、新旧进程互斥及双向 WAL 恢复。本次只更新源码，未发布镜像。 [部署注意事项](../cat-two-product-development/references/deployment.md#备份和升级)
- **2026-12-29 22:28**　G3 为网页引用选择增加纯文本摘要，在同一 SQLite 快照中核验模糊标签和批注来源后分页，正文与 MCP 保持原有读取方式。G4 按业务组合存储接口，缩小每日回顾和找相关的依赖。Go 全量、回顾与存储和服务端竞态、前端 1477 项、生产构建、Chromium 引用保存与应用冒烟、协议生成和安全检查通过。1 万条模拟笔记的前 16 条 Protobuf 响应从 24288 缩至 684 字节。额外检查依赖声明仍有基线相同的 10 个诊断。未发布镜像。
- **2026-12-30 19:22**　修复完整 TypeScript 检查中的 10 项声明错误。更新 TanStack Query 与调试工具补丁、兼容 Babel 7 的 Vite 插件组合，补上编译器声明所需的 Zod 开发依赖，删除两份废弃的弹窗类型声明。pnpm lint 恢复检查依赖声明。冻结锁文件全新安装、显式声明检查、前端 1477 项、Go 全量、生产构建、Chromium 应用冒烟与安全扫描通过。外置缓存的开发模式探针失败，默认 Vite 配置下的调试面板打开、筛选、关闭验证通过。
- **2026-12-30 20:07**　更新浅色主题、首页与回收站。宽屏单列 676 px，正文 16/27 px，中文标签与多列高度估算同步调整。11 栏设置共用响应式布局，主题选择按账号顺序保存，修复首次上传和还原后再上传的壁纸滑杆。前端 lint、生产构建、177 个单测文件（含分批复测）、编辑器 12 项和隔离应用冒烟通过。云端 Chromium 完成 47 组设置尺寸检查和帧采样，120 Hz 实机待验。
- **2026-12-30 22:31**　统一侧栏主文字、编辑器与笔记正文的字号。「设置 → 编辑器 → 外观」提供 14 至 20px 选择，默认 15px，偏好保存在当前浏览器。前端静态检查、1482 项单元测试、生产构建、生产包浏览器冒烟和 12 项编辑器样式测试通过。Chromium 核对中英文、浅色、深色、纸张、跟随系统、272px 侧栏、刷新后字号与草稿恢复及两种编辑模式下的专注字号。
- **2026-12-30 22:43**　合入 main 的响应式设置与正文排版更新，沿用 16px 默认字号和 27px 默认行高。字号仍可选 14 至 20px，多列卡片按当前字号预估换行与高度。主题保存回归、字号与多列相关 47 项测试、前端 lint、生产构建、Chromium 应用冒烟、12 项编辑器样式测试和两项安全扫描通过。
