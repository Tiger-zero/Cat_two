---
name: cat-two-product-development
description: 开发 Cat_two 单账户笔记的功能和业务逻辑。用于笔记、标签、附件、回收站、ZIP 导入导出、会话权限、SQLite、网页接口、MCP、Telegram 和企业微信集成。
---

# Cat_two 产品与业务开发

Cat_two 是单账户自托管笔记应用，用于记录、整理与同步笔记。首次设置创建唯一管理员。日常使用同一账户的私有笔记列表，回收站单独管理已删除的卡片。正文使用 Markdown。核对部署实例时，从网页 Connect `InstanceService.GetInstanceProfile` 获取 `version` 和 `commit`。 [功能与实现](references/product-guide.md) · [外部接口](references/external-api.md)

Cat_two 的唯一数据库是 SQLite。仓库开发流程、验证和镜像交付使用总体开发 Skill。部署、升级和恢复见部署指南。桌面布局、颜色、字体、编辑器控件和交互视觉验收使用 UI 开发 Skill。操作部署中的笔记或配置 Codex 时使用 MCP Skill。 [总体开发](../cat-two-development/SKILL.md) · [部署与维护](references/deployment.md) · [桌面 UI 开发](../cat-two-ui-development/SKILL.md) · [MCP 使用](../cat-two-mcp/SKILL.md)

## 笔记标识与写入

- 已有笔记用稳定的 `memos/<uid>` 资源名引用，详情页为 `/memos/<uid>`。创建可以省略 `memoId` 由服务端生成，或传 1 至 36 位字母、数字及中间的连字符。数据库内部 ID 仅供存储层使用。编辑和从回收站恢复时沿用资源名。 [笔记协议](../../../proto/api/memo_service.proto) · [标识校验](../../../internal/identifier/resource_name.go)
- 网页 Connect 和个人 MCP 复用笔记服务的作者权限和写入校验。新建时一并保存正文、附件绑定及引用。创建重试沿用显式 `memoId`、`idempotent: true` 和原请求字段。同一账号以相同请求重试返回成功创建的笔记，已被使用但不匹配的 ID 返回冲突。网断后保留创建快照和已上传文件，避免重复创建或上传。 [新建](../../../server/api/memo_create_helpers.go) · [编辑器保存](../../../web/src/components/MemoEditor/edit/hooks/useMemoSave.ts)
- 通过个人 MCP 新建笔记时，服务端在 Markdown 正文中添加 `#MCP连接`。正文已包含解析后路径完全匹配的标签时沿用原文。自动添加只在笔记新建时执行。 [令牌创建笔记](references/external-api.md#令牌创建笔记)
- 更新使用读取时的 `revision` 作为 `expectedRevision`。`updateMask` 明确选中的字段，更新 `content` 时提交完整 Markdown。版本冲突时保留草稿和待上传附件，重新取回服务端内容后核对。局部修改继续尊重其他字段已有状态。 [更新协议](../../../proto/api/memo_service.proto) · [MCP 示例](references/external-api.md#mcp-查找与共同创作)
- 网页草稿首次成功保存时，由服务端记录笔记的 `createTime`。已有笔记在网页编辑器内的创建时间为只读，更新时间可调整。日期筛选、按日统计与 MCP 日期使用 `Asia/Shanghai`。日历和按日筛选只看笔记创建日期，切换到按更新时间排序仅改变列表顺序。首页再次点同一日期可取消日期筛选。标签路径用 `/` 分层，选父标签时纳入子路径。笔记列表使用稳定分页参数，支持关键词、CEL、日期范围、媒体、来源和标签分组。旧链接中多个标签仍须全部命中。网页和 MCP 的结构化条件共用 Go 的 [MemoSearchFilter](../../../server/api/memo_service_filter.go)，高级 CEL 独立编译后取交集。 [网页组合筛选](references/external-api.md#网页组合筛选) [日期工具](../../../web/src/lib/calendar-utils.ts) · [统计和标签接口](references/external-api.md#统计和标签) · [CEL](../../../filter/README.md)
- 编辑器手动选择引用时用 [网页摘要查询](references/external-api.md#引用候选)。先核对作者、模糊标签与批注来源链，再分页。手动查找不受「永不回顾」和回顾日期限制。

## 找相关

- [查询](../../../store/db/sqlite/memo_related.go) 在同一只读事务中核对作者、未回收的顶层笔记、现存批注来源链、模糊标签与「永不回顾」。当前笔记也需通过核验。普通回顾的日期及入选范围不限制这次查询。彻底删除来源时，沿用现有规则清除关联，仍存在的独立批注按自身权限和标签判断。
- [排序](../../../core/review/related.go) 每条只保留最强原因，依次为双向显式引用、直接批注或来源、共同完整叶标签。同级按共同叶标签数量降序、创建时间降序、资源名升序取前 5 条。隐藏同标签时优先排除重叠的引用和批注。优先核验引用与批注，共同标签候选按排名每批核验 64 条，凑满 5 条或读完即停。只读取入选摘要，不写任何关系。[网页接口](references/external-api.md#找相关)

## 正文历史

SQLite [迁移](../../../store/migration/sqlite/26.12.28.sql) 在正文确实改变时，在原事务内保存旧 Markdown、作者、笔记 ID、修订及覆盖时刻。网页、MCP、覆盖导入和批量标签重写共用同一规则，快照失败则原提交回滚。只改附件、关联、置顶或时间不新增历史。按写入时刻保留 30 天，不依赖旧正文文件。查阅和恢复的边界见[版本接口](references/external-api.md#正文历史)与[备份和升级](references/deployment.md#备份和升级)。

## 批注

批注复用普通笔记创建。网页以 `memo.annotationOf` 指定原笔记，服务端在同一次创建中写入来源关联，并把原笔记当前的标签补入批注正文。原笔记和批注分别编辑、回收和恢复。通过 `ListMemos.annotationOf` 按页读取直接批注，按标签回看则走现有笔记筛选。ZIP 1.1 记录来源关系。 [批注用法](references/product-guide.md#用批注持续记录一个目标) · [笔记协议](../../../proto/api/memo_service.proto)

## 今日回顾

- 使用 [Daily](../../../core/review/daily.go) 打开当天清单，首次进入才对元数据选卡，事务内复核入选资格。同一存储、账户、上海日期与规则版本的并发首开共享选卡过程，等待方独立读取和核验当天清单。上海今日零点前的笔记默认取 8 条，可选 4 或 12 条，前 7 个自然日未入选者优先。新建清单时清理 30 天窗口外的记录。即使空清单也保留至次日。
- 选卡和事务重验共享 [资格规则](../../../store/review.go)。沿现存批注关系逐级核验来源，任一模糊规则优先于普通匹配。无法安全解析的模糊正则会阻止选卡，禁止改用空规则重试。回收、永久删除、笔记标签变化及账户模糊设置更新在同一事务内作废相关条目，再恢复也不会补位。 [接口与会话](references/external-api.md#今日回顾)

- [账户规则](../../../store/review_settings.go) 复用私有设置和版本检查。按上海自然月回推并截到目标月末，按标签路径匹配分支。首次打开前普通设置即时生效，已有清单时可预约次日变更或撤销。永不回顾立即生效，覆盖批注的来源链。改名时永不回顾保留原路径并加入目标路径，原路径可手动解除。标签变更无法安全映射时暂停回顾，等待用户核对。
- [回顾批注](../../../server/api/review_annotation.go) 复用笔记创建和幂等校验，提交时在事务内重验当日条目及来源修订。确认资源名后单独写已读。跨日仅可核对原请求，禁止补写旧进度。

## 标签

- `#标签` 可以写在正文任意位置，多个标签用空格分开。斜杠分隔层级，`#读书/散文` 也会出现在「读书」分支。输入框的 `#` 按钮和键入 `#` 共用标签建议。 [多级标签参考](https://help.flomoapp.com/basic/tag.html)
- 侧栏树形和平铺都按名称排序，数字前缀可用于安排顺序。父标签筛选包含下级路径，统计对同一篇笔记只计一次。网页标签的配色和内容模糊规则保存在当前账户的标签设置中。简单规则复用概览计数，跨分支的规则由 Go 批量按笔记去重。网页和 MCP 都可查找无标签笔记，正文的代码和链接内的 `#` 不构成标签。 [接口与计数](references/external-api.md#统计和标签)
- 标签菜单的重命名接受完整目标路径。删除分支时可移除标签并保留笔记，或将匹配笔记移入可恢复的回收站。操作包含下级标签。移动笔记保留原标签和关联内容。 [标签操作](../../../server/api/memo_tag_routes.go)

## 附件、回收站和 ZIP

- 分块上传或常规上传先生成 `attachments/<uid>` 资源名，再由笔记提交绑定。附件集合更新提交完整列表，正文里的托管附件链接必须与绑定一致。未绑定文件只对上传者开放，绑定后随笔记作者权限。纯附件笔记也可保存。 [上传协议](../../../proto/api/attachment_service.proto) · [绑定](../../../server/api/memo_attachment_service.go) · [文件服务](../../../server/fileserver/README.md)
- 笔记移入回收站后保留正文、附件及评论子树 30 天。恢复后重新出现在笔记列表。彻底删除以数据库提交为准，失败的文件清理由后台任务重试。 [回收站接口](../../../server/api/memo_trash_handler.go) · [存储](../../../store/memo_trash.go)
- `memos-export` 1.x ZIP 包含 `manifest.json`、每篇笔记的 Markdown 和 JSON 元数据及附件数据或外链。可导出整个账户或最多 100 条指定笔记。导入支持预演、保留现有、覆盖和创建副本，应结合逐条报告核对附件、引用、标签和评论层级。新建导入时一并保存正文、附件和置顶设置。旧版 ZIP 中标为归档的笔记作为普通笔记导入。 [归档格式](../../../core/memoexport/format.go) · [导入实现](../../../server/api/user_service_memo_import.go) · [恢复与升级](references/product-guide.md#数据备份和升级)

## 本地文件存储

- 个人模式 SQLite 管理账户、笔记元数据、标签、引用、正文内容哈希和搜索所需的正文副本。应用从数据目录下的 `notes/` 读取并校验 Markdown 文件，新附件写入 `assets/`。文件发布成功后提交 SQLite 中的引用。通过网页或 MCP 更新，保持文件、引用与搜索一致。 [正文文件](../../../store/memo_body.go) · [附件写入](../../../store/attachment_files.go)

## 账户与集成

- 网页用管理员密码登录，可开启验证器两步验证。服务端保护唯一活跃管理员，删除或停用这个账号的请求会被拒绝。笔记和统计按作者校验。每次登录建立独立会话，同 IP 连续 6 次密码失败会持久封禁该地址。管理员可在「设置 → 安全」解封。 [登录与解封](references/deployment.md#登录防护和-ip-解封) · [账户与可见性](references/external-api.md#凭据和可见性)
- 网页登录会话以登录或最近一次笔记编辑为起点。满 45 分钟未编辑后，浏览器提示重新登录，服务端拒绝旧会话的访问和续期。浏览、搜索、滚动、同步和令牌轮换均不延长此期限。 [会话记录](../../../store/user_session.go) · [网页续期](references/external-api.md#凭据和可见性)
- 网页通过 Connect、`/internal/` 和 `/file/` 完成会话、笔记、设置和文件操作。`/mcp` 使用专用令牌，校验有效期、撤销及读写范围。设置和管理接口按网页会话校验对应权限。扩展 MCP 时核对已启用的工具、数据归属、分页、写入重试、限流和令牌撤销。网页实时更新用 SSE，断线后重新读取。 [外部接口](references/external-api.md) · [MCP 协议](../../../server/mcp/README.md) · [公网部署](references/deployment.md#在公网部署)
- Telegram 私聊和企业微信自建应用只接收授权发件人的文本，通过消息 ID 去重，保存成管理员的私有笔记并添加 `#Telegram` 或 `#微信`。保存后尝试在原会话回复 `Yes!`。企业微信走签名加密的 `/integrations/wecom` 回调，Telegram 主动轮询。 [收件部署](references/deployment.md#telegram-和企业微信收件) · [写入和去重](../../../server/api/memo_capture.go)
- 企业微信公网回调可在「设置 → 通知」单独保存。域名可带端口，默认用 HTTPS 并补齐 `/integrations/wecom`。已明确填写的 HTTP 或 HTTPS URL 保留协议与端口，公网入口把请求转发给固定回调路由。企业微信保存配置时发出验签解密的 GET 请求，之后用 POST 推送消息。 [部署示例](references/deployment.md#企业微信自建应用) · [企业微信回调配置](https://developer.work.weixin.qq.com/document/path/90930)
- 「设置 → 通知」可分别启停两条收件渠道。首次保存前各自沿用容器配置，保存后按渠道即时生效。令牌和密钥留空保留原值。「设置 → 网络」配置 Telegram 轮询和回复的出站代理，首次保存前遵循 `HTTPS_PROXY` 和 `NO_PROXY`，手动关闭后直连。渠道密钥和代理 URL 加密存入实例数据库，查询返回状态、渠道标识、凭据配置状态和已保存代理的协议、主机及端口。 [设置接口](../../../server/api/capture_settings.go) · [加密持久化](../../../core/messagecapture/repository.go) · [网络代理](references/deployment.md#telegram-网络代理)

## 支持的内容格式

富文本和 Markdown 模式编辑同一份正文，从创建区的「＋ → Markdown 模式」切换。网页 Connect 和 MCP 写入工具都把完整 Markdown 放入 `content`。在 Markdown 模式用纯文本粘贴可保留原写法，富文本粘贴会转换标记。 [编辑器说明](../../../web/src/components/MemoEditor/README.md#formatting-and-source-mode)

| 入口 | 可用格式 |
| --- | --- |
| 底部快捷按钮 | 标签、粗体、斜体、无序列表、有序列表、待办清单、代码块。 |
| 底部「更多格式」 | 正文、一级至三级标题、删除线、行内代码、引用、表格、分割线和网页链接。 |
| 富文本 `/` 菜单 | 还可插入四级标题、提示块和可折叠章节。 |
| Markdown 结构 | `#` 至 `######` 标题、`>` 引用、嵌套有序和无序列表、`- [ ]` 与 `- [x]` 任务、带列对齐的 GFM 管道表格、`---` 分割线。单个换行会显示为换行。 |
| Markdown 行内和代码 | `**粗体**`、`*斜体*`、`~~删除线~~`、行内代码、带语言标记的围栏代码、链接、站内锚点、图片、`#标签/子标签` 和 `@用户名`。 |
| Markdown 扩展 | GitHub 风格提示块 `> [!NOTE]`、`> [!TIP]`、`> [!IMPORTANT]`、`> [!WARNING]`、`> [!CAUTION]`，后续行以 `>` 开头。支持脚注、KaTeX 行内 `$…$` 及独立 `$$`、`mermaid` 围栏，以及允许列表中的 `<details>`、`<summary>`、`<kbd>`、`<sub>`、`<sup>` 等 HTML。 |
| 附件与图片 | PNG、JPEG、GIF、WebP 可预览。音视频播放依浏览器支持，PDF 可由浏览器打开，Word、Excel 等普通附件可下载。笔记可导出为 PNG 图片。 |

格式判断以仓库中的解析器、渲染器和允许列表为准。 [解析配置](../../../web/src/lib/memo-ast.ts) · [渲染扩展](../../../web/src/lib/memo-markdown.ts) · [HTML 允许列表](../../../web/src/lib/html-sanitize-schema.ts)

## 验证改动

1. 在新建 SQLite 数据库或独立容器卷按实际入口验证新建、编辑、草稿恢复、搜索、回收站、附件及当前 ZIP 导出再导入。涉及存储格式时验证重启回读和不兼容数据库拒绝启动。 [SQLite 验证命令](../../../store/test/README.md)
2. 覆盖匿名请求、当前账号、过期与撤销凭据。用实际网页 Connect、原生 HTTP 或 MCP 路径验证写入和可见性。检查 MCP 工具发现、只读拒绝写入、分页和上海日期边界。 [API 用例](../../../server/test/) · [MCP 用例](../../../server/mcp/)
3. 收件和代理改动验证设置保存、重启后还原、渠道停用、允许和拒绝的发件人、重复投递、成功确认及代理的独立生效。更新对应功能和接口说明，在总体开发 Skill 记录改动与验证结果。 [收件运行时](../../../server/message_capture.go) · [总体开发记录](../cat-two-development/SKILL.md#开发记录)
