# Cat_two 功能与实现

Cat_two 是面向单账户使用的自托管笔记应用，通过 Docker 部署，在桌面浏览器中使用。SQLite 保存笔记索引和账户设置，Markdown 正文和上传的附件保存在实例数据目录。当前版本启动时拒绝不兼容的旧库。核对在用镜像时，读取网页 Connect `InstanceService.GetInstanceProfile` 的 `version` 和 `commit`。 [部署与维护](deployment.md)

## 网页里的功能

- 「设置 → 安全 → 黑名单 IP」供管理员查看连续输错密码后被禁止登录的 IP、封禁时间及解除入口。封禁随 SQLite 保存。 [登录规则和主机解封](deployment.md#登录防护和-ip-解封)

| 功能 | 当前用法 | 代码入口 |
| --- | --- | --- |
| 登录和安全 | 首次启动从数据卷读取一次性初始化码，再按页面引导创建管理员，随后关闭网页注册。管理员可在「设置 → 系统」编辑服务器名称、选择每周起始日或修改密码。在「我的账户」可启用验证器两步验证。服务端会拒绝删除唯一管理员，并保留账户及其笔记。丢失验证器时可从运行中的容器恢复。 | [登录与会话](external-api.md#凭据和可见性) · [账户服务](../../../../server/api/user_service.go) · [恢复步骤](deployment.md#重置两步验证) |
| 日历和笔记列表 | 「日历」打开笔记列表。侧栏默认展示近十周。浅绿表示当天有笔记，灰白表示没有。日历按全部笔记的创建日期着色，按日筛选也使用创建日期。切换为按更新时间排序只改变列表顺序。点月份切到单月，点年月返回近十周。点日期格筛选当天的笔记，再点同一格或点筛选标签的「×」清除日期筛选。例如，选中昨天并在今天首次保存网页草稿，笔记的创建日期仍是今天。日历、时间显示和日期筛选用 `Asia/Shanghai`。旧按日链接会转到当前列表。 | [首页](../../../../web/src/pages/Home.tsx) · [日期工具](../../../../web/src/lib/calendar-utils.ts) · [旧日历链接](../../../../web/src/router/LegacyCalendarRedirect.tsx) |
| 找相关 | 在笔记详情或今日回顾中点「找相关」。列表按显式引用、批注或来源、共同标签的顺序显示，最多 5 条，每条只出现一次。开启「隐藏同标签」会同时排除有共同叶标签的引用或批注。例如「工作/阅读」与「工作/出差」只有相同的上级标签，不算重叠。在回顾中点结果会打开新标签页，返回原卡不会改变进度。可在偏好设置的本机选项中关闭入口。 |
| 历史版本 | 打开笔记菜单的「历史版本」，选择时间，对照当前正文。先处理本地草稿。确认恢复只替换文字，并保留被替换的版本。图片已解绑时可以复制旧文字。只记录升级后最近 30 天内的修改。 | [历史弹窗](../../../../web/src/components/MemoHistoryDialog.tsx) · [备份](deployment.md#备份和升级) |
| 今日回顾 | 首页日历下方打开。每天默认 8 条旧笔记，可选 4 或 12 条。卡片会说明近 7 天是否入选过。读到批注时，可点「查看来源」，再点「返回批注」，进度不变。点「已读」或「跳过」自动前进，关闭后可续读。完成后可「再看一遍」，把跳过改为已读。断网时隐藏正文，重连后核验。 | [阅读面板](../../../../web/src/components/DailyReviewDialog.tsx) · [访问规则](external-api.md#今日回顾) |
| 回顾设置 | 时间可选全部或近 1、3、6、12 个月。包含任一所选标签及其子标签，或只选无标签，排除优先。已有当日清单时，普通调整次日生效，选「沿用今天的设置」并保存即可取消。加入「永不回顾」、模糊或回收后，相关笔记及批注立即退出，当天不补位。 | [设置面板](../../../../web/src/components/ReviewRuleDialog.tsx) |
| 写回顾批注 | 确认来源和继承的标签后保存为独立笔记，原文不变。批注已保存但进度失败时只重试进度。跨日从原笔记的「批注」找回草稿，提交结果不明时先核对原请求。 | [批注编辑器](../../../../web/src/components/MemoActionMenu/AnnotationEditorDialog.tsx) |
| 笔记时间 | 网页笔记在服务端首次成功保存时取得创建时间。即使稍后编辑或切换排序，阅读卡片右下角始终显示这次保存的上海时间，格式为 `YYYY-MM-DD HH:mm`。点击时间可打开笔记详情。编辑已有笔记时可查看创建时间并调整更新时间。 | [卡片时间](../../../../web/src/components/MemoView/components/MemoTimestamp.tsx) · [编辑器时间控件](../../../../web/src/components/MemoEditor/edit/components/TimestampPopover.tsx) |
| 待办清单 | 点击笔记输入框底部的「待办清单」，输入第一项，按 Enter 继续添加下一项。也可选中已有段落再转换。编辑时和保存后都可以直接勾选事项。完成项的文字会出现删除线，取消勾选即可恢复。 | [编辑器工具栏](../../../../web/src/components/MemoEditor/edit/Toolbar/FormattingControls.tsx) |
| 侧栏统计 | 首页日历上方显示当前账户的回收站以外的主笔记数、不同的标签路径数和记录天数。记录天数按上海时区的笔记创建日期去重。统计复用侧栏查询，随笔记变更更新，独立于当前筛选和列表排序。 | [统计查询](../../../../web/src/hooks/useFilteredMemoStats.ts) · [统计接口](external-api.md#统计和标签) |
| 搜索和筛选 | 在首页输入「海运 报价」，选「上月」「有图片」，包含「工作」并排除「作废」，点「搜索」。结果须包含两个词，匹配「工作/报价」，跳过「工作室」。取消会放弃本次修改。可以逐个移除条件，或切到表达式模式填写 CEL。当天有笔记但没有符合条件的结果时，点「查看当天全部」仅保留日期，点「清除筛选」则移除所有条件。从回收站或详情搜索时，结果在主页显示。搜索范围是回收站以外的笔记。旧的 `/archived` 链接打开同一份主页列表。「全部笔记」可按创建时间或更新时间排序、筛选来源及多选导出。网页创建记为「网页端」，旧笔记缺少来源时显示「未记录」。旧 `/views` 链接会打开笔记列表。 | [搜索](../../../../web/src/components/AppSidebar/QuickFindDialog.tsx) · [列表菜单](../../../../web/src/components/MemoFeedMenu.tsx) · [CEL](../../../../filter/README.md) |
| 标签 | 侧栏按名称展示标签，选中父标签会包含下级路径。同一笔记在一个分支只计一次。重命名可移动整个分支，目标已存在时合并。删除可仅移除分支标签，或把匹配笔记移入回收站。置顶按账户在当前浏览器保存。「设置 → 标签」可整理斜杠两侧的空格。 | [标签侧栏](../../../../web/src/components/AppSidebar/TagsSection.tsx) · [标签接口](external-api.md#统计和标签) |
| 编辑和草稿 | 从首页右侧输入框新建笔记。双击已有卡片的正文或其边框内的留白即可就地编辑这张笔记，也可从卡片菜单选择「编辑」。双击编辑默认开启，可在「设置 → 偏好设置」中按设备调整。富文本和 Markdown 源码共用格式操作，从「＋ → Markdown 模式」切换。草稿和待上传附件保存在当前浏览器。重新打开首页且首页草稿为空时，可恢复同一账号在旧侧栏入口留下的草稿。打开已有笔记时，符合当前版本的编辑草稿可恢复。遇到版本冲突，编辑器会提示。 | [首页](../../../../web/src/pages/Home.tsx) · [编辑器与格式](../../../../web/src/components/MemoEditor/README.md) · [保存逻辑](../../../../web/src/components/MemoEditor/edit/hooks/useMemoSave.ts) |
| 附件 | 用回形针添加图片、PDF、Word、Excel 等文件。可以只添加附件并保存。保存后可预览图片或下载文档，部分图片可涂画。站内下载使用当前网页会话，遇到错误时页面会显示状态。 | [附件组件](../../../../web/src/components/MemoMetadata/Attachment/) · [上传](../../../../server/api/attachment_upload.go) · [下载](../../../../web/src/lib/attachment-download.ts) |
| 私有访问和置顶 | 笔记、统计及附件只对所属账号开放，当前账户只能读写自己的内容。详情支持笔记引用、评论、反应和导出为图片。常用卡片可置顶。 | [访问规则](../../../../core/access/memo.go) · [详情](../../../../web/src/pages/MemoDetail.tsx) |
| 回收站 | 进入回收站后，右侧显示已删除的笔记，左侧保留原列表的日历和标签。点击日期或标签可以回到对应列表并筛选。创建者可恢复笔记或彻底删除。恢复后，笔记及其附件重新出现在主页，笔记可再次搜索。超过 30 天后由服务端定期清理。彻底删除以数据库提交结果为准，文件清理失败会由后台任务重试。 | [回收站页面](../../../../web/src/pages/Trash.tsx) · [回收站接口](../../../../server/api/memo_trash_handler.go) · [保留规则](../../../../store/memo_trash.go) |
| 设置 | 从账号菜单打开独立设置弹窗。左侧选择分区，右侧滚动查看设置。点右上角「×」或按 Esc 回到原笔记位置，筛选和草稿会保留。旧版 `/setting#分区` 链接在首页打开对应分区。默认简体中文，可切换英语。主题可跟随系统，也可选浅色、深色和纸张。可配置账号资料、媒体元数据和编辑偏好。受支持的手机浏览器可把网页加到主屏幕，默认使用小猫图标。 | [设置弹窗](../../../../web/src/components/Settings/SettingsDialog.tsx) · [设置项](../../../../web/src/components/Settings/settingSections.ts) · [语言](../../../../web/src/i18n.ts) · [主题](../../../../web/src/themes/) · [网页应用配置](../../../../web/public/site.webmanifest) |

桌面布局、编辑器吸顶与聚焦状态、侧栏和标签样式、配色及字体见 UI 开发 Skill。支持的功能以本页及网页实际界面为准。 [桌面 UI 开发](../../cat-two-ui-development/SKILL.md) · [API 变更记录](../../../../proto/api/CHANGELOG.md)

将其他工具生成的总结同步到 Cat_two 时，在 MCP 工具的 `body.content` 提交原始 Markdown。在网页手动录入时，可用 Markdown 模式纯文本粘贴。 [Markdown 与附件格式](../SKILL.md#支持的内容格式)

### 调整字体大小

在「设置 → 编辑器 → 外观」中选择 14 至 20px 的字号。说明文字会同步预览，侧栏导航、标签、输入框和笔记正文立即生效。选择「16 px（默认）」可恢复原字号。偏好只保存在当前浏览器，切换 Markdown 模式会沿用所选字号。

### 设置主页和登录页壁纸

打开「设置 → 偏好设置 → 外观」，上传一张 JPEG、PNG 或 WebP 图片（最大 10 MiB）。第一次上传使用 45% 不透明度，拖动滑块可同时查看浅色和深色预览。0% 显示主题底色，100% 显示原图。桌面首页侧栏中的账号、统计和标签区会透出壁纸，日历的月份标题和日期网格始终使用不透明的主题底色。点击「恢复默认」移除个人壁纸，浅色主页回到纯白画布。个人壁纸随账户保存在实例数据目录的 `user-wallpapers/`，换浏览器登录后也能使用。 [外观设置](../../../../web/src/components/Settings/HomeWallpaperSetting.tsx)

管理员可在同一处切换「登录页必应壁纸」。默认开启，服务器每 8 小时从必应近期图片中选择另一张。断网时继续使用上次成功下载的图片，尚无缓存时显示主题底色。实例每 3 天清理 `cache/login-wallpaper/` 中过期的旧图，保留当前展示的图片供离线登录使用。 [登录页壁纸服务](../../../../server/loginwallpaper/)

### 用批注持续记录一个目标

在一张带有 `#减肥` 的笔记上打开「⋯ → 批注」，写下今天的感悟并保存。首页会出现一张独立卡片，显示「关联自」和蓝色箭头。批注在这次保存时继承原笔记的标签，也可以在正文里添加自己的标签。以后可以继续给同一张笔记写批注。

点击蓝色箭头，左侧显示原笔记，右侧按创建时间从新到旧列出同标签记录，包括单独写的笔记。原笔记有多个标签时可切换查看，也可以选择「此笔记的批注」。点击原卡片的批注条数可直接进入这个范围。无标签的笔记同样支持批注。 [回看界面](../../../../web/src/components/AnnotationReviewDialog.tsx)

## 前端、服务端和数据库

```mermaid
flowchart LR
  Web["网页与编辑器"] --> Client["React Query 和 Connect"]
  Client --> API["Go API 与作者权限"]
  MCP["MCP 客户端"] --> Access["连接令牌"]
  Access --> API
  Access --> Personal["按作者查询"]
  Personal --> Store["Store"]
  API --> Store
  Store --> SQLite["SQLite 元数据与查询"]
  Store --> Markdown["本地 Markdown 正文"]
  API --> Files["本地附件"]
  API --> SSE["SSE 变更通知"]
  SSE --> Client
```

- 浏览器以 React、TypeScript 和 Vite 实现。路由及上下文携带筛选和显示偏好，React Query 管理读取和缓存。[路由](../../../../web/src/router/index.tsx) · [上下文](../../../../web/src/contexts/) · [请求 Hooks](../../../../web/src/hooks/)
- Go 服务初始化 SQLite 并提供嵌入网页、Connect、`/internal/` 会话路由、文件服务、MCP 和 `/healthz`。网页先上传附件，再提交 Markdown、附件引用和时间。写入时后端记录作者、刷新标签和正文属性。编辑提交字段掩码，SSE 通知其他页面重新取数。 [启动入口](../../../../cmd/memos/main.go) · [保存逻辑](../../../../web/src/components/MemoEditor/edit/services/memoService.ts) · [笔记服务](../../../../server/api/memo_service.go) · [实时刷新](../../../../web/src/hooks/useLiveMemoRefresh.ts)
- 新建草稿在保存前记录创建 ID 和提交内容，响应中断后可重试原请求。编辑按笔记修订号提交，冲突会保留草稿，供用户载入当前笔记并核对。ZIP 导入新建时一并提交正文、附件和置顶设置。 [草稿提交](../../../../web/src/components/MemoEditor/edit/hooks/useMemoSave.ts) · [原子写入](../../../../server/api/user_service_memo_import.go)
- Store 管理 SQLite 数据读写和迁移。Cat_two 使用 SQLite 作为唯一数据库，默认生产数据库文件为 `memos_prod.db`，使用 WAL。 [数据层](../../../../store/doc.go) · [SQLite](../../../../store/db/sqlite/sqlite.go)

## 数据、备份和升级

- Docker 和 NAS 共用一份 Compose，默认将 `cat_two_data` 命名卷挂载到 `/var/opt/memos`。NAS 可以直接替换服务的挂载源，指向宿主机绝对路径。重建当前实例时备份实际数据源、保留项目和挂载，并确保运行身份可读写。从 0.17 或 0.18 更新时沿用原卷。 [Compose 配置](../../../../compose.yaml) · [备份和升级](deployment.md#备份和升级)
- 「设置 → 存储」集中显示数据目录和使用量。笔记正文保存在 `notes/` 的 Markdown 文件，新附件保存在 `assets/`。SQLite 管理账户、笔记元数据、标签、引用和搜索索引。通过网页或 MCP 修改内容，由应用一并更新文件和索引。 [存储设置](../../../../web/src/components/Settings/StorageSection.tsx)
- 完整实例备份使用一致性快照，或先停止服务再复制数据目录和部署配置。同一次备份的 SQLite 和文件目录一起恢复。升级前的备份可用对应的旧镜像读取。用备份副本和独立 Compose 项目验证恢复。 [恢复操作](deployment.md#备份和升级)
- 多选可导出最多 100 条笔记，也可在「设置 → 导出和导入」导出整个账户的笔记。ZIP 含 Markdown、笔记元数据和附件。导入时先预演，可保留现有、覆盖或创建副本。完成后根据逐项报告检查附件、引用、评论和置顶设置。 [导入导出](../../../../web/src/components/Settings/MemoExportSection.tsx) · [归档格式](../../../../core/memoexport/format.go)
- 旧版 ZIP 中标为归档的卡片会作为普通笔记导入，并保留同一作者的评论层级。ZIP 原样保存附件字节及 Live Photo 配对信息。恢复前校验附件摘要。覆盖时相同 UID 的附件变更与该篇笔记一起提交。导入会检查解压大小和压缩比。覆盖导入时，归档未携带的笔记引用仍保留。 [评论规则](../../../../store/memo_comment.go) · [ZIP 读写](../../../../core/memoexport/) · [导入实现](../../../../server/api/user_service_memo_import.go)

## 外部集成

- MCP 工具参数、凭据的权限、分页、写回 Markdown 和消息收件的约定集中维护在外部接口参考。 [外部接口](external-api.md) · [公网部署](deployment.md#在公网部署)
- 用 MCP 新建的笔记带有 `#MCP连接`，可从侧栏选择该标签查找。这个正文标签可像其他标签一样编辑和移除。 [令牌创建笔记](external-api.md#令牌创建笔记)
- 「设置 → 通知」可分别启用 Telegram Bot 私聊和企业微信自建应用，接收指定发件人的文本。消息写成管理员的私有笔记并自动标记 `#Telegram` 或 `#微信`，保存后尝试在原会话回复 `Yes!`。如果没有收到回执，可先在首页按渠道标签查找这条笔记。通过「设置 → 网络」可为 Telegram 轮询和回复指定代理。保存设置后立即生效，配置随数据卷保留。 [配置说明](deployment.md#telegram-和企业微信收件) · [代理说明](deployment.md#telegram-网络代理) · [笔记写入](../../../../server/api/memo_capture.go)

在「设置 → MCP」为每个外部客户端分别创建连接，停用某个客户端时可删除它的连接。专用 MCP 令牌创建后可通过 Streamable HTTP 调用 `/mcp`，有效期为 7 天（默认）、14 天、1 个日历年或永久。令牌可选只读或读写，默认读写。到期或删除连接后，下一次请求被拒绝。设置会显示权限、首次连接的客户端 IP 和令牌到期时间。 [API](../../../../proto/api/README.md) · [接入 Codex](../../../../plugins/cat-two-notes/README.md#连接-nas)

| MCP 工作流 | 工具 |
| --- | --- |
| 核对账户 | `auth_get_current_user` |
| 查询笔记 | `memo_search` 按字面关键词、标签、创建日、是否置顶等条件筛选活跃笔记。日期用上海时区并包含首尾。按 CEL 查询可用 `memo_list_memos`。 |
| 读取正文和附件信息 | `memo_batch_get` 按名称批量读取笔记正文。`memo_get_memo` 返回单条笔记及其附件元数据。附件文件在网页中下载。 |
| 发现标签 | `tag_tree` 和 `tag_search` 按路径返回本人活跃笔记的标签，父路径的数量包含下级笔记。 |
| 创建或更新 | 用 `memo_create_memo` 或 `memo_update_memo` 写 Markdown。笔记插件在保存前预览并等用户确认。 |

旧镜像可用工具发现结果选择原有查询和逐条读取工具。参数、结果分页和兼容用法见工具说明。[MCP 参数与范围](../../../../server/mcp/README.md#tool-surface) · [笔记工作流](../../../../plugins/cat-two-notes/skills/organize-notes/SKILL.md)

开发、测试和镜像发布流程见项目开发文档。 [总体开发](../../cat-two-development/SKILL.md) · [镜像构建与发布](../../cat-two-development/references/container-release.md)
