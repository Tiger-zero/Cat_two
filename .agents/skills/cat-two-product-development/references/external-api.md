# Cat_two 外部接口

AI 客户端和自动化通过 `/mcp` 查找、整理和写回笔记。Telegram 和企业微信用于收取消息。附件传输、回收站、ZIP 导入和导出由网页登录会话完成。升级后旧通用 REST 路径 `/api` 和 `/api/*` 返回 `404`，旧个人访问令牌（PAT）失效。开发新工具时，用已部署实例的 `tools/list` 确认工具名称和参数。 [API 变更记录](../../../../proto/api/CHANGELOG.md) · [版本与部署](deployment.md#备份和升级)

## 凭据和可见性

- **登录防护** 同一 IP 连续 6 次密码验证失败会被禁止发起新的登录。第 6 次及之后的登录请求返回 `403` 和 `LOGIN_IP_BLOCKED`。登录和续期用标准 `Set-Cookie` 和 `Cookie` 处理刷新令牌。每次登录有独立会话 ID，退出或撤销该会话后，后续请求会拒绝其访问和刷新凭据。黑名单由管理员会话在网页中维护。 [解封说明](deployment.md#登录防护和-ip-解封)
- **MCP** 连接到 `/mcp`，使用 Streamable HTTP，在每次请求发送 `Authorization: Bearer <MCP 连接令牌>`。在「设置 → MCP」创建，支持 7 天（默认）、14 天、1 个日历年或永久。创建时可选 `read_only` 或 `read_write`，默认和旧连接为读写。签发永久或读写令牌时，网页会核对当前密码和已启用的两步验证码。到期或删除后下一次请求会被拒绝。给各个客户端分别创建连接，可单独删除。 [连接说明](../../../../server/mcp/README.md#connecting-a-client) · [管理权限](../../../../server/api/mcp_connection_handler.go)
- **数据** 仅活跃的笔记作者可读写其笔记。网页和 MCP 提供当前账户的私有笔记。详情链接也需要登录和作者权限。网页登录前可读取实例概况及登录页使用的 GENERAL、ACCESS 设置。旧实例标签规则需管理员登录后读取。首次注册完成后，服务端关闭新账号注册。 [笔记权限](../../../../core/access/memo.go) · [实例设置](../../../../server/api/instance_service.go)

网页通过 Connect `AuthService` 登录、刷新及退出。查看部署的 `version` 和 `commit` 时，在浏览器开发者工具的网络请求中读取 `InstanceService.GetInstanceProfile` 的响应。 [认证协议](../../../../proto/api/auth_service.proto) · [Connect 入口](../../../../server/api/connect_services.go) · [会话实现](../../../../server/api/auth_service_session.go)

网页在编辑时向 `POST /internal/session/activity` 上报活动。请求使用当前站点的浏览器 `Origin` 和网页访问令牌的 Bearer 请求头，无需请求体。成功时返回 `idleExpiresAt`。服务端以最近一次登录或编辑活动后的 45 分钟作为空闲期限，刷新 Cookie 或访问令牌不会顺延此期限。过期后原会话无法再次上报活动。 [接口检查](../../../../server/api/auth_session_activity.go) · [会话持久化](../../../../store/user_session.go)

## 网页组合筛选

网页把条件保存在首页 URL 的 `filter` 参数中，经 [MemoFilterContext](../../../../web/src/contexts/MemoFilterContext.tsx) 还原为条件列表。[查询构造器](../../../../web/src/hooks/useMemoFilters.ts) 将普通条件写入 `ListMemos.search`，作者和高级 CEL 保留在 `filter`。网页与 MCP 的 `memo_search` 共用 [Go 查询构造器](../../../../server/api/memo_service_filter.go)。布尔值未传时不限，显式传 `false` 时匹配否定条件。服务端分别编译结构化条件和原始 CEL，取交集并校验作者权限。MCP 工具参数保持兼容。

| 首页链接 | 命中规则 |
| --- | --- |
| `/?filter=tagSearch%3Awork%2CtagSearch%3Aquote` | 旧链接须同时匹配 work 和 quote |
| `/?filter=includeAny%3Awork%2CincludeAny%3Aquote` | 匹配 work 或 quote |
| `/?filter=includeAny%3Awork%2CexcludeAny%3Avoid` | 匹配 work，剔除匹配 void 的笔记 |
| `/?filter=createdRange%3A2026-11-01..2026-11-30%2Cproperty.hasImage%3A` | 上海时间 11 月创建且带图 |
| `/?filter=property.hasImage%3A%2Cproperty.hasAttachments%3A` | 同时带图和已绑定附件 |

- 标签匹配完整路径或其下级。每个分组内部取并集，排除组整体取反。组间、多个关键词和多个媒体条件取交集。无标签与正向标签互斥。图片包括正文内嵌图和图片附件，附件只统计已绑定的文件。
- 创建范围含首尾两天，按上海起日零点到末日的次日零点前计算。首尾相同的范围和单日统一按 `displayTime` 处理，日历再次点击可取消。排序不影响范围。无效日期或范围显示「日期无效」且不返回笔记。
- 保存链接时先用 `encodeURIComponent` 编码各值，拼成逗号分隔的 `factor:value` 后交给 `URLSearchParams`。例如标签 `a,b` 最终为 `/?filter=includeAny%3Aa%252Cb`。网页先检查输入长度，服务端按原始 CEL（含作者）与结构化条件展开后的总长度校验，上限为 8,192 个 Unicode 码点。

## 引用候选

[MemoService.ListMemos](../../../../proto/api/memo_service.proto) 省略 `view` 或使用 `FULL` 时沿用完整笔记响应。网页会话使用 `SUMMARY` 搜索引用目标，沿用相同的作者权限、`filter`、`search`、排序和分页参数。切换查询条件或视图时从第一页开始。MCP 工具不接受 `view`，保留原有的完整笔记和每页 4 MiB 正文预算。

[SQLite 查询](../../../../store/db/sqlite/memo_summary.go) 在同一只读事务内核验候选及每级批注来源，排除模糊标签、不可读来源和循环关系。按可见结果分页。无法解析隐私规则时停止返回候选。关键词可匹配整篇搜索副本，生成摘要只读取入选笔记的前 1024 个字符。每项只含 `name`、`createTime` 和可空的纯文本 `snippet`，不读取 Markdown 文件、附件、反应或关联卡片。

## 找相关

仅网页会话可调用 [MemoService.ListRelatedMemos](../../../../server/api/memo_related.go)。传入 `parent`（如 `memos/draft`）和可选的 `hideSharedTags`，每项包含资源名、创建时间、纯文字摘要、最强匹配原因及共同叶标签。返回最多 5 项，过滤后可为空。来源不存在或不可读时统一返回 `NotFound`，隐私规则无法核实时返回 `FailedPrecondition`。客户端重新核验时先清空结果。查询不创建引用、回顾清单或阅读记录，MCP 工具保持不变。

## 正文历史

只有持有效网页登录会话的作者能查看未回收笔记的历史。两个只读方法都接收 `parent`（如 `memos/draft`）。MCP 写入也保留旧版本，MCP 工具目录不增加历史读取方法。[协议](../../../../proto/api/memo_service.proto) · [服务](../../../../server/api/memo_history.go)

- `MemoService.ListMemoVersions` 按历史修订倒序只返回修订号和快照时间，默认每页 30 条，最多 100 条。把非零 `nextBeforeRevision` 作为下一次的 `beforeRevision`。
- `MemoService.GetMemoVersion` 按 `revision` 读取一版 Markdown。`canRestore` 表示当前绑定可满足该版本的内嵌图片要求。本地文件还须存在、为普通文件且大小匹配。预览和正文变更时均检查，缺失时只允许复制文字。
- 恢复用 `UpdateMemo` 提交名称、旧正文、当前笔记的 `expectedRevision` 和只含 `content` 的更新掩码。当前修订是完整的不透明字符串，不能用历史数字代替。提交时重新校验附件和修订，冲突后重新比较。创建时间、现有附件和手动关系保留。

## 今日回顾

仅登录中的网页会话可调用 [ReviewService](../../../../proto/api/review_service.proto)。打开面板才由 `GetOrCreateDailyReview` 生成当日清单，返回上海日期、版本、有效条目、状态和计数。通过 `GetReviewItem` 逐条读取笔记正文、创建时间与允许访问的本地附件。请求使用 `memos/<uid>`，不提供关联摘要或自动外链预览。通过 `SetReviewState` 提交跳过或已读。已读优先，重放不会使进度倒退。同一日失效的条目不会重新加入。跨日需重新打开。

`GetReviewRule` 读取本账户的生效规则、版本、次日预约及永不回顾分支，不创建当日清单。`SaveReviewRule` 携带 `expected_version`、`rule` 和 `never`，版本冲突返回 `Aborted`，需重新读取。条数可选 4、8、12，月份 0 表示全部。已有清单时普通修改延至 `pending_day`，保存当前规则可取消预约。永不回顾立即生效。`needs_review` 提示需核对标签并重新保存。

`GetReviewItem` 返回的笔记含来源修订和叶标签。`recently_selected` 指示这张卡是否在此前 7 个自然日入选过。读取批注的直接来源时传原批注卡的 `day` 和 `memo`，设置 `show_source` 为真。服务端按核验过的来源链取正文，返回前复核权限，阅读来源不写进度。

`CreateReviewAnnotation` 携带 `day`、`expected_revision` 和完整的 `create`，其中 `memo_id` 固定，`idempotent` 为真，`memo.annotation_of` 指向原卡。响应丢失时重发原请求，确认 `memo_name` 后再写已读。进度失败只重试 `SetReviewState`。跨日禁止新建旧批注或补写进度。

若 `review.changed` 仅涉及进度，服务端发送 `progressOnly: true`，客户端只刷新当天清单。其他变更先清空回顾和相关笔记的旧预览，再向服务端核验。修改标签设置时，通知额外携带 `tagsChanged: true`，提示各窗口同步本人的模糊规则。阅读与更新进度不会延长 45 分钟的无编辑期限。MCP 无回顾工具。 [实现](../../../../server/api/review_service.go)

## MCP 查找与共同创作

用 `tools/list` 发现实际工具及 JSON Schema，以 `auth_get_current_user` 核对账号。只读连接可发现并调用 7 个查询工具。读写连接另提供 `memo_create_memo` 和 `memo_update_memo`。这 9 个工具由服务端显式注册，内置 OpenAPI 文档为部分工具提供参数和返回值定义。工具返回 `isError` 时按失败处理，成功时读取 `structuredContent`。 [服务实现](../../../../server/mcp/service.go) · [工具说明](../../../../server/mcp/README.md#tool-surface)

| 工具 | 参数和范围 |
| --- | --- |
| `auth_get_current_user` | 空对象 `{}`。 |
| `memo_search` | 搜索回收站以外的主笔记。`query` 是忽略大小写的字面子串，`tag` 含下级标签。`hasTags` 按有无标签筛选。可同时传 `startDate`、`endDate`（上海时区创建日期，`YYYY-MM-DD`，含当天）、`hasIncompleteTasks`、`hasAttachments`、`pinned`（布尔值）及 `creationChannel`（`web`、`telegram`、`browser_extension`、`wechat`、`unknown`）。`orderBy` 支持 `create_time` 或 `update_time` 加 `asc` 或 `desc`，默认 `create_time desc`。每页 1 至 50 条，默认 20。 |
| `memo_list_memos` | 按 `filter`、`orderBy`、`pageSize`、`pageToken` 查询当前账户在回收站以外的主笔记。`filter` 接受 CEL。查询直接批注时传 `annotationOf: "memos/<uid>"`。 |
| `memo_batch_get` | `names` 接受 1 至 50 个 `memos/<uid>` 字符串。返回 `memos`（含修订号）和 `unavailable`。每批正文合计最多 4 MiB，超出时拆分请求。找不到的、其他人所有的和回收站里的名称都会进入 `unavailable`。 |
| `memo_get_memo` | 传 `{"memo":"memos/<uid>"}` 读取正文和附件元数据。也可用于旧镜像逐条读取。 |
| `tag_tree` / `tag_search` | 读取回收站以外主笔记的标签路径与含下级路径的笔记数。用整数 `offset` 和 `pageSize` 翻页，默认 0 和 50，每页最多 200。从 `nextOffset` 继续。`tag_search` 另需非空字符串 `query`。 |
| `memo_create_memo` | 传 `{"body":{"content":"# 标题\n\n- [ ] 待办\n\n#项目/Cat_two"}}`。省略 `body.createTime` 时由服务端在首次成功保存时记录创建时间。导入历史笔记的客户端也可在创建请求中显式传入 RFC 3339 时间。设置顶层 `memoId` 和 `idempotent: true` 后，可重试相同请求。 |
| `memo_update_memo` | 传 `{"memo":"memos/<uid>","updateMask":"content","expectedRevision":"读取时的修订号","body":{"content":"完整正文"}}`。只更新掩码选定的字段。旧修订号会返回工具冲突错误。 |

`memo_search` 和 `memo_list_memos` 每页返回最多 4 MiB 的 Markdown。达到上限时，即使本页条数少于 `pageSize`，也请用 `nextPageToken` 继续，并沿用查询条件与顺序。若单条超过上限，按错误提示用 `memo_get_memo` 读取该笔记，再用错误中提供的 `pageToken` 继续。分页请求遇到并发修改时可用相同游标重试。

写回前展示完整 Markdown，取得用户确认。更新原笔记时使用读取结果中的 `revision`，发生冲突后重新读回并核对预览。创建请求响应中断时可用原 `memoId`、`idempotent` 和原始字段重试，匹配时返回已保存的记录。 [分页及写入工作流](../../../../plugins/cat-two-notes/skills/organize-notes/SKILL.md) · [新建参数](../../../../proto/api/memo_service.proto)

## 令牌创建笔记

通过 `memo_create_memo` 新建笔记时，服务端将 `#MCP连接` 写入保存的 Markdown 正文。正文已经解析出路径恰为 `MCP连接` 的标签时沿用原文。幂等重试继续提交原请求字段及相同的 `memoId`，匹配时返回已保存的笔记。 [笔记新建入口](../../../../server/api/memo_service.go) · [创建重试](../../../../server/api/memo_create_helpers.go)

该规则仅用于上述新建请求。网页登录创建沿用提交的正文，Telegram 和企业微信收件各自添加渠道标签。后续编辑可按普通标签修改或移除 `#MCP连接`，旧笔记正文按原样保留。可用侧栏标签筛选，或通过 MCP `memo_search` 的 `tag: "MCP连接"` 找到这类笔记。 [标签筛选](#统计和标签) · [收件渠道](#变更通知和收件)

## 网页接口

网页在 `/memos.api.*` 使用 Connect，并通过 `/internal/` 处理下列原生 HTTP 请求。这些路由是网页实现的一部分。需要账户数据时，使用同源网页的有效会话。`/file/` 提供附件、头像和 ZIP 下载，并核对相应的会话及作者权限。 [网页传输](../../../../web/src/connect.ts) · [路由](../../../../server/api/api.go) · [文件服务](../../../../server/fileserver/README.md)

| 网页操作 | 请求 |
| --- | --- |
| 笔记录入、修改和移入回收站 | Connect `MemoService`。正文为 Markdown，更新提交字段掩码和读到的修订号。 |
| 查看和管理回收站 | `GET /internal/trash`、`POST /internal/trash/{uid}/restore`、`DELETE /internal/trash/{uid}`。 |
| 附件上传与绑定 | Connect `AttachmentService` 和 `MemoService`。分块上传用 `UploadAttachment`，绑定提交完整附件集合。 |
| ZIP 导出与导入 | `GET` 或 `HEAD /file/users/{username}/export`，选导时用重复的 `memo` 参数，最多 100 条。ZIP 分块导入用 Connect `UserService.ImportMemos`，可先预演。 |
| 两步验证与登录封禁 | `GET /internal/auth/totp`，`POST /internal/auth/totp/{setup,enable,disable}`。`GET /internal/auth/loginBlocklist`，`DELETE /internal/auth/loginBlocklist/{ip}`。 |
| MCP 连接设置 | `GET`、`POST /internal/mcpConnections` 查询或创建，`POST /internal/mcpConnections/{id}/decision` 提交 `{"action":"revoke"}` 撤销，`DELETE /internal/mcpConnections/{id}` 删除记录。 |
| 设置登录页壁纸 | 管理员通过 Connect `InstanceService.UpdateInstanceSetting` 更新 `instance/settings/GENERAL` 的 `disableLoginWallpaper`。网页只提交该字段的掩码。登录页通过 `GET /auth/wallpaper` 获取可用图片地址。 |
| 设置个人主页壁纸 | 在有效网页会话中访问 `/internal/home-wallpaper`。用 `GET` 读取，`PUT` 上传图片，`PATCH` 修改不透明度，`DELETE` 恢复默认。 |

个人 MCP 可以返回附件元数据。上传、下载附件正文、删除笔记、回收站和 ZIP 操作在网页登录后完成。[附件协议](../../../../proto/api/attachment_service.proto) · [回收站实现](../../../../server/api/memo_trash_handler.go) · [ZIP 导出](../../../../server/fileserver/memo_export.go) · [导入协议](../../../../proto/api/user_service.proto)

## 统计和标签

- 登录后的首页侧栏与编辑器标签建议共用当前账户的 `UserService.GetUserStats` 查询。指定 `view=OVERVIEW` 时，服务端一次读取回收站以外主笔记的创建时间与标签，返回总数、上海创建日统计和标签分支计数。账户存储用量单独用 `STORAGE` 查询。 [统计协议](../../../../proto/api/user_service.proto) · [权限与查询](../../../../server/api/user_service_stats.go) · [日期聚合](../../../../web/src/hooks/useFilteredMemoStats.ts)
- 标签设置中，网页按原有正则语义解析规则，跨分支的计数通过 `TAG_RULES` 批量请求。每批最多 128 条规则、共 8,192 个路径。字面前缀可直接传递。单条复杂正则展开后仍超限时不显示计数，以免跨批累加重复笔记。 [规则拆分](../../../../web/src/lib/tag.ts)
- 三种指定视图限本人使用，不能同时带 `filter` 或启用 `activityByDay`。省略 `view` 时保留原筛选、时间明细与按日统计。
- 网页通过 `POST /internal/tags/{rename,delete,normalize}` 移动标签分支、从正文移除标签、将匹配笔记移入回收站或整理斜杠两侧的空格。操作限定当前账户。 [标签写入](../../../../server/api/memo_tag_routes.go)
- 网页和 MCP 的分支统计对每篇笔记只计一次，并兼容缺少父路径的旧索引。网页可用「无标签」筛选，MCP `memo_search` 可传 `hasTags: false`。 [分支计数](../../../../core/memopayload/tags.go) · [MCP 标签工具](#mcp-查找与共同创作)

## 变更通知和收件

- 网页连接 `GET /internal/sse` 接收变更通知。收到 `{"type":"memo.changed"}` 后重新读取列表或详情。通知不含笔记、标签名或账号信息。SSE 只发送连接期间的事件，断线重连后重新查询笔记和设置。 [SSE 路由](../../../../server/api/sse_handler.go) · [事件定义](../../../../server/api/sse_hub.go)
- Telegram Bot 私聊通过长轮询主动接收消息。企业微信自建应用走 `/integrations/wecom` 的 `GET` 验证及 `POST` 回调，校验签名并解密消息。启用前按部署说明配置发件人。接入只保存纯文本，由唯一活跃管理员持有，加入渠道标签，按消息 ID 去重，保存后尝试回复 `Yes!`。 [收件配置](deployment.md#telegram-和企业微信收件) · [写入与去重](../../../../server/api/memo_capture.go)
- 「通知」和「网络」使用 `/internal/notificationSettings` 和 `/internal/networkSettings` 的 `GET` 与 `PATCH`，要求活跃的管理员网页登录会话。读取返回启用状态、来源、渠道标识及凭据是否已设置。网络设置通过 `proxyAddress` 返回已保存代理的协议、主机和端口。完整代理 URL 通过 `proxyUrl` 写入，代理认证信息和渠道密钥只写。渠道密钥留空保留旧值。 [设置接口](../../../../server/api/capture_settings.go)
- 企业微信配置中的 `wecom.callbackUrl` 是可读的手动公网地址。`PATCH` 省略该字段时保留原值，传空字符串时清除。`wecomDefaultCallbackUrl` 来自符合格式的实例公网域名。两者都支持 HTTP 或 HTTPS 和显式端口，填写裸域名时默认使用 HTTPS。保存只校验格式，公网连通性以企业微信后台的 GET 验证为准。 [地址格式](../../../../core/messagecapture/wecom_callback.go) · [接收消息与事件](https://developer.work.weixin.qq.com/document/path/90238)
- 通知更新提交一条渠道，`telegram` 用 `enabled`、`userId` 和 `botToken`，`wecom` 用 `enabled`、`corpId`、`agentId`、`userId`、`callbackToken` 和 `encodingAesKey`。首次保存前各渠道读取容器环境，手动启停按保存值生效。企业微信回调路径由通知设置返回。 [通知配置](../../../../core/messagecapture/configuration.go)
- 网络更新提交 `enabled` 和可选的 `proxyUrl`，接受 HTTP、HTTPS、SOCKS5 和 SOCKS5H。省略地址会保留原地址和凭据，传新地址会替换原值。停用时传空字符串会同时清除地址和凭据。代理用于 Telegram 轮询和回复。未保存时遵循容器的环境代理与 `NO_PROXY`，保存为停用时直连。 [代理规则](../../../../core/messagecapture/network.go) · [部署配置](deployment.md#telegram-网络代理)

## 共创能力演进

批量整理结果使用可追溯的来源链接和精简的变更记录。日常应用内刷新走 SSE，需要可靠的跨服务通知时再单独定义事件内容、签名、重试和断线补偿。
