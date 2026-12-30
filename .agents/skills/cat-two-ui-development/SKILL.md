---
name: cat-two-ui-development
description: 设计、实现和验收 Cat_two 桌面网页界面。用于桌面布局、主题、侧栏和标签、笔记编辑和列表、设置弹窗、可访问性及浏览器回归。
---

# Cat_two 界面开发

Cat_two 是单账户自托管笔记。以桌面浏览器里的记录、检索和整理流程作为界面设计与验收范围。参考其他应用时，提取交互需求和布局问题，沿用 Cat_two 的组件、主题和状态管理，保持产品自己的界面。用户要求先确认预览时，以当前 Cat_two 页面制作预览，确认后再修改源码。 [桌面设计与配色](references/desktop-visual-design.md) · [项目开发](../cat-two-development/SKILL.md) · [产品开发](../cat-two-product-development/SKILL.md)

## 设计系统与实现约定

- 开始之前阅读安装依赖后可用的 `web/node_modules/@usememos/ui/llms.txt`。控件复用 `@usememos/ui` 的组件。组件缺少能力时，按其 `custom-components.md` 用 Base UI 补足。路由链接和自定义触发器等需要特殊元素时，使用 `buttonClasses()`、`menuClasses()`、`badgeClasses()` 保持样式和状态一致。 [主题说明](../../../web/src/themes/README.md)
- 使用 Tailwind CSS v4、`cn()` 与 `bg-mu-surface`、`text-mu-text-secondary`、`rounded-mu-md` 等语义类。旧配色名 `muted-foreground`、`destructive`、`popover` 用对应设计令牌替换。应用面板复用 `memos-panel`。字号使用 `mu-caption`、`mu-body`、`mu-label`、`mu-title` 等字级，避免 Tailwind 的字号工具类。品牌字标和随图标盒缩放的表情符号使用各自已有规则。字段字号由控件尺寸决定，各视口保持一致。 [全局样式](../../../web/src/index.css)
- 菜单使用固定密度。`Menu.Root` 和 `menuClasses()` 省略 `size`，菜单行避免用 `mu-compact` 调整密度，紧凑的三点触发按钮沿用 `sm`。
- 自定义控件用 `mu-focus` 并预留真实的 1px 边框，无边框视觉时用透明边框。保留该样式的焦点轮廓，避免叠加 `ring-*`、`focus-visible:ring-*` 或用 `outline-none` 覆盖。屏幕阅读器辅助文字用 `mu-visually-hidden`，仅聚焦时显现的控件用 `sr-only focus-visible:not-sr-only`。包组件外的 Lucide 小图标用 `mu-icon-xs`（12px）、`mu-icon-sm`（14px）或 `mu-icon`（16px），由类统一设定尺寸和笔画，避免单独使用 Tailwind 尺寸类或设置 `strokeWidth`。
- 使用 `@/` 绝对导入。Biome 使用 2 空格缩进、双引号、分号和 140 字符行宽。服务端数据放在 React Query 并复用查询 hooks，界面状态放在组件或 Context。生成的 `web/src/types/proto/` 通过 Proto 流程更新，保持在 Biome 改写范围之外。 [查询 hooks](../../../web/src/hooks/) · [仓库规范](../../../AGENTS.md)
- 用 `useTranslate` 引用文案。新增英文键时补齐所有已配置语言的译文，当前为简体中文 `zh-Hans`。复数资源用 `key_one`、`key_other` 等形式，调用时传基础键和 `count`。有意义的状态要能被键盘和辅助技术访问。为仅图标的按钮提供可读名称，分清选中、焦点、禁用和加载状态。 [翻译工具](../../../web/src/utils/i18n.ts) · [资源测试](../../../web/tests/locale-resources.test.ts)

## 今日回顾

入口放在首页日历和标签之间。沿用侧栏选中样式和 Dialog 的焦点管理，关闭后保留原输入与筛选。逐条加载正文、本站附件和近 7 天入选说明。用占位文字代替正文中的图片。查看批注来源时按需核验，返回原卡保留进度。仅进度变化时刷新清单。笔记变化、重连和恢复前台时先隐藏旧内容，再依次核验清单、正文和已打开的关联结果。 [弹窗](../../../web/src/components/DailyReviewDialog.tsx) · [查询](../../../web/src/hooks/useDailyReview.ts)

面板和偏好设置共用[回顾设置](../../../web/src/components/ReviewRuleDialog.tsx)，显示预约日期和撤销入口。回顾打开期间，编辑器和下层笔记列表暂停加载外图和链接预览。沿用[批注编辑器](../../../web/src/components/MemoActionMenu/AnnotationEditorDialog.tsx)，展示来源和继承的叶标签。关闭或取消不推进进度。来源变动需先复核，跨日可从原卡找回草稿。另一窗口改动草稿后，仅可放弃本页副本。已提交的批注变更时，可打开已保存的笔记核对。结束核对保留文字及新增附件，移除上次提交的附件和行内图片，不标已读。

## 桌面骨架、主题与侧栏

- `RootLayout` 管理居中的桌面工作区、侧栏、路由内容及全局弹窗。浅色和深色桌面首页的侧栏默认 360px，其他页面和主题默认 320px。拖动分隔手柄调整，范围为 272px 至 400px，双击复位。键盘聚焦手柄后可用方向键调整，Home 和 End 可到达宽度边界。宽度偏好保存在当前浏览器，渲染会按窗口限宽。浅色和深色桌面首页与回收站的单列工作区上限为 1176px，窗口宽 1200px 起栏距为 44px，默认侧栏下笔记列宽 676px，其他常规单列为 1064px，多列为 1280px，自动列或全宽由显示设置决定。 [页面骨架](../../../web/src/layouts/RootLayout.tsx) · [侧栏宽度](../../../web/src/components/AppSidebar/useSidebarWidth.ts) · [调整手柄](../../../web/src/components/AppSidebar/SidebarResizeHandle.tsx)
- 主题偏好支持浅色、深色、跟随系统和纸张。跟随系统时先解析实际配色，再设置 `<html data-theme>`。浅色主题下，首页、回收站、侧栏和日历使用 `#FAFAFA` 画布，输入框和卡片用白底及浅灰边框。正文和辅助字分别用 `#181818`、`#626862`。三种主题的侧栏日历默认展示近十周，可切换到单月。有笔记时浅色用 `#ACD6AB`，深色和纸张用 `#ACDFC6`，灰白 `#EBEDEC` 表示没有笔记。格内无数字和圆点，选中时加外框。悬停或键盘聚焦时在月份下方显示日期、星期和条数，按钮的无障碍名称提供相同信息。系统请求增强对比度时，有记录的格子加细内边。深色用纯白字，画布、侧栏、搜索按钮、编辑器、笔记卡片和设置面板共用 `#121212` 底色。笔记正文统一 16px 字号和 27px 行高，拉丁字符与数字优先使用内置 Barlow，中文使用平台字体回退。纸张主题沿用暖棕色配对。 [配色表](references/desktop-visual-design.md#cat_two-主题) · [日历](../../../web/src/components/ActivityCalendar/CalendarGrid.tsx) · [正文排版](../../../web/src/components/MemoEditor/README.md)
- 左侧看板使用内收的独立滚动面板，与右侧工作区留出 24px 至 44px 间隔。账户、统计、日历、标签与回收站处于同一滚动区域。浅色和深色桌面首页的统计和日历间距为 16px，日历下方预留一行提示，标签行间距为 8px，其余桌面样式使用 28px 和 6px。桌面标签行高 38px，展开的标签树用引导线标出层级。默认头像使用 Cat_two 小猫图标，自定义头像优先显示。 [侧栏](../../../web/src/components/AppSidebar/AppSidebar.tsx) · [侧栏间距](../../../web/src/components/AppSidebar/sidebar-layout.ts) · [头像](../../../web/src/components/UserAvatar.tsx)
- 侧栏统计显示当前账户的回收站以外的主笔记数、不同标签路径数和记录天数。侧栏、日历和编辑器标签建议共用 `OVERVIEW` 查询，随笔记变更更新，独立于列表筛选和排序。账户存储和标签规则按需查询。日期展示、日历方格、按日筛选和记录天数都以 `Asia/Shanghai` 为准。 [统计组件](../../../web/src/components/AppSidebar/CollectionStats.tsx) · [统计查询](../../../web/src/hooks/useFilteredMemoStats.ts) · [时区逻辑](../../../web/src/lib/time-zone.ts)
- 标签的置顶、树形和列表选中行在浅色下使用 `#EAF4E8` 背景和 `#306B3D` 文字，深色下使用 `#397354` 背景和白字，回收站选中使用同一行样式。纸张模式使用自身的强调色。标签计数在鼠标进入标签区或键盘焦点进入区内时可见，辅助技术仍可读取。打开回收站时右侧切换为已删除的笔记，左侧保留主页日历和标签。点日期或标签返回主页筛选。 [标签](../../../web/src/components/AppSidebar/TagsSection.tsx) · [统一行状态](../../../web/src/components/AppSidebar/SidebarRow.tsx) · [回收站](../../../web/src/pages/Trash.tsx)
- 普通标签按名称排序，保留置顶顺序。标签行菜单用确认弹窗区分仅移除标签和把笔记移入回收站。点击侧栏标签替换正向标签，保留日期、排除组和查询。改名或合并同步更新筛选中的标签路径，删除只移除对应分支。 [标签菜单](../../../web/src/components/AppSidebar/TagsSection.tsx)
- [搜索弹窗](../../../web/src/components/AppSidebar/QuickFindDialog.tsx) 与回顾规则共用 [标签选择器](../../../web/src/components/TagPathField.tsx)。日期、媒体和标签先暂存，提交后更新 URL，取消不改变列表。无标签只清除正向标签。旧链接的多个标签保留交集，选择「包含任一」时组内取并集。前进、后退和刷新从 URL 恢复，条件可单独移除。

## 找相关

[共用弹窗](../../../web/src/components/RelatedMemosDialog.tsx) 从笔记详情和今日回顾按需打开。本机开关独立于「历史版本」。关闭入口或未展开时不请求候选。按最强原因、上海创建时间和文字摘要展示，仅补充摘要里没出现的共同标签。从详情进入另一张卡时，返回链接指向上一张详情，点标签则带着原列表的其他筛选与排序回首页。从回顾打开结果使用新标签页，保留原卡进度。恢复前台后若原卡仍有效，保留弹窗和「隐藏同标签」选项。复用回顾的权限刷新逻辑，离线、切换标签页、重新核验和出错时不显示旧预览。禁止渲染历史或相关笔记中的远程资源。

## 历史版本

[卡片菜单](../../../web/src/components/MemoActionMenu/MemoActionMenu.tsx) 提供「历史版本」。[对照窗口](../../../web/src/components/MemoHistoryDialog.tsx) 先检查编辑草稿及暂存附件，再按需读取旧正文。以纯文字标出差异范围，禁止自动加载旧链接或图片。提交前再查草稿，修订变更后重新确认。偏好设置只控制本设备的入口，关闭入口不改变服务端 30 天保存期。

## 笔记列表与编辑器

- [链接备忘录](../../../web/src/components/MemoEditor/edit/hooks/useLinkMemo.ts) 在打开并取得用户设置后查询，输入停顿 300 毫秒再请求。换词、切换账号、变更标签隐私或关闭时撤下旧候选并取消请求。摘要只存在于弹窗，按纯文字展示，空摘要显示资源名。当前笔记隐藏，已引用项禁用，键盘可选。加载失败和无匹配分开提示。

- 已保存笔记的「⋯ → 批注」打开聚焦编辑器。批注卡片上的蓝色箭头用于回看原笔记及同标签的记录，原卡片上的批注条数用于只看直接批注。宽屏并排显示原笔记和记录，窄屏纵向排列。敏感笔记在卡片和批注回看中先显示揭示按钮，按下后再加载正文和附件。评论预览、引用选择器和引用列表用资源名标识敏感笔记。 [批注入口](../../../web/src/components/MemoActionMenu/AnnotationEditorDialog.tsx) · [回看笔记](../../../web/src/components/AnnotationReviewDialog.tsx)
- 首页复用 `PagedMemoList` 的 `renderStickyHeader`，桌面的顶部留白放在吸顶区域内，列表菜单、搜索入口和新笔记输入框从首次滚动到列表末尾都停在初始位置。「全部笔记」标题为 20px、字重 650，卡片创建时间为 14px。常规单列中，编辑器、筛选和卡片之间保持 16px 的间距。调整单列、双列、三列或自动列时，复用现有可用宽度计算，保留加载、翻页、紧凑模式和列宽不足时的回退。 [首页](../../../web/src/pages/Home.tsx) · [列表菜单](../../../web/src/components/MemoFeedMenu.tsx) · [分页列表](../../../web/src/components/PagedMemoList/PagedMemoList.tsx)
- 浅色笔记的默认标签为 `#306B3D` 字色、`#EAF4E8` 背景。深色阅读区保留 `#5783F7` 字色。编辑器使用主题的编辑色，自定义标签沿用用户配置。 [阅读区字色](../../../web/src/components/MemoEditor/view/memo-content.css) · [标签配色](../../../web/src/lib/markdownStyles.ts)
- 日历旁的显示设置弹层以侧栏触发器为锚点，使用 `positionMethod="fixed"`。在两列模式打开弹层后滚动右侧列表，验证弹层相对触发器保持稳定。滚动左侧时，右侧笔记位置也应保持稳定。浅色和深色桌面侧栏隐藏滚动条，滚轮、触控板和键盘焦点仍可滚动到末尾的回收站。 [显示设置弹层](../../../web/src/components/MemoDisplaySettingMenu.tsx) · [侧栏滚动](../../../web/src/components/AppSidebar/AppSidebar.tsx)
- 首页从右侧输入框创建。桌面默认高度紧凑，聚焦后展开，浅色与深色的聚焦边框分别用 `#398346` 和 `#30CF79`。失焦后收起，长内容在书写框内部滚动。右侧仍能在读到较早笔记时直接记录。 [输入框布局](../../../web/src/components/MemoEditor/edit/editor.css) · [首页入口](../../../web/src/pages/Home.tsx)
- 通过 `MemoEditor` 看笔记、编辑和新建，已有笔记传资源名，新笔记传草稿种子。「偏好设置」中的双击编辑默认开启，开关保存在当前浏览器。开启时，双击某张卡片的正文或其边框内的留白，会在这张卡片内打开与菜单「编辑」相同的编辑器。卡片之间的间隙和页面空白属于列表背景。卡片内的标签、链接和待办框保留各自的点击操作。富文本与 Markdown 源码共用正文、格式操作、链接校验和渲染绑定。从底部「＋ → Markdown 模式」切换，「待办清单」与无序列表、有序列表并列在输入框底部。富文本和阅读卡片共用待办样式，勾选框与首行文字垂直居中，完成项以删除线标记。多段待办、带围栏代码的待办与嵌套子任务可各自勾选。点击时只提交所选任务的标记，沿用版本检查。样式由共享主题、扩展或外层容器提供。 [编辑器结构](../../../web/src/components/MemoEditor/README.md) · [Markdown 主题](../../../web/src/lib/memo-markdown.ts) · [支持的格式](../cat-two-product-development/SKILL.md#支持的内容格式)
- 紧凑卡片的右下角显示已保存笔记的创建时间，按上海时区显示到分钟。列表中的时间可点进详情，详情页内以文本显示。已有笔记的创建时间为只读，编辑器时间控件支持修改更新时间。 [卡片时间](../../../web/src/components/MemoView/components/MemoTimestamp.tsx) · [时间控件](../../../web/src/components/MemoEditor/edit/components/TimestampPopover.tsx)
- 日历和日期筛选固定使用上海时区的创建日，列表排序不改变日期范围。在首页再次点击同一天可取消日期筛选，保留其他筛选条件。网页草稿首次成功保存时取得服务端创建时间。保存失败后保留草稿和已经上传的附件，重试复用该次请求所用的创建 ID。编辑冲突时提示复核，并保留原草稿和待传文件。成功后复用现有缓存更新与恢复路径。 [保存逻辑](../../../web/src/components/MemoEditor/edit/hooks/useMemoSave.ts) · [已有笔记查询](../../../web/src/hooks/useMemoQueries.ts)
- 从登录或最后一次笔记编辑开始计时，45 分钟无编辑时转到登录页。正文输入、格式、附件与待办更改属于编辑，同会话的多标签页共享期限。渲染、自动保存本地草稿、打开编辑器、浏览和后台同步均不计为编辑。重新登录后沿用已有草稿恢复流程。 [网页登录会话](../../../web/src/auth-state.ts)

## 设置和反馈

- 「设置 → 编辑器 → 外观」的字号保存在当前浏览器，默认 16px。侧栏导航和标签、编辑器、笔记正文及设置中的预览共用 `--memos-note-font-size`。正文行高比字号多 11px，专注模式在所选字号上加 2px。侧栏保留紧凑行高，月份、统计与时间保留各自的字级。 [编辑器设置](../../../web/src/components/Settings/EditorSection.tsx) · [本机偏好](../../../web/src/hooks/useDevicePreferences.ts)
- 「偏好设置 → 外观」用可键盘操作的四张主题卡片，和侧栏、账户菜单共用按账户排队的保存与失败回退逻辑。保留跟随系统选项。个人首页壁纸默认未设置。首次上传后显示双预览和不透明度滑块，初始值为 45%。拖动时只刷新预览，一次调节结束时提交一次。0% 隐藏但保留图片，恢复默认会删除个人壁纸。主页和吸顶编辑器背板共用同一视口坐标，笔记卡片与输入框保留各主题的实色底。浅色设置弹窗的分组边框和分隔线使用中性浅灰色。 [壁纸预览](../../../web/src/components/Settings/HomeWallpaperSetting.tsx) · [主题令牌](../../../web/src/themes/default.css)
- 管理员可在壁纸分组控制普通登录页和管理员登录页的 Bing 壁纸。默认开启，浏览器从本实例读取图片并显示 Bing 提供的署名。已打开的登录页按服务端轮换时间换图。首次初始化页沿用主题画布。 [登录页](../../../web/src/components/AuthPageLayout.tsx) · [开关](../../../web/src/components/Settings/LoginWallpaperSetting.tsx) · [刷新与回退](../../../web/src/hooks/useLoginWallpaper.ts)
- 账户菜单从全局页面骨架打开设置弹窗，最大尺寸为 1056 × 736px，两栏独立滚动。窗口宽度低于 700px 时先显示目录，选择栏目进入详情，返回时恢复目录焦点。带有效栏目参数的链接直达内容。通过 `settingSections.ts` 注册栏目和权限范围，管理员配置归入管理员分区。点关闭按钮或按 Esc 时保留笔记区域的浏览位置、筛选与草稿。从菜单打开时，关闭后返还焦点。旧版 `/setting#分区` 链接沿用相应兼容入口。 [设置弹窗](../../../web/src/components/Settings/SettingsDialog.tsx) · [栏目注册](../../../web/src/components/Settings/settingSections.ts)
- 「MCP」分区只管理 MCP 专用连接。用当前页面的 Connect 和会话请求完成设置、附件上传、回收站及 ZIP 验收。文件下载走 `/file/`。 [网页接口](../cat-two-product-development/references/external-api.md#网页接口)
- 设置左侧当前项与标签共用 `SidebarRow` 的选中样式。设置内另有选中指示条，纸张模式使用自身的选中色。 [设置导航](../../../web/src/components/Settings/SettingsContent.tsx) · [统一行状态](../../../web/src/components/AppSidebar/SidebarRow.tsx)
- 「我的账号」提供唯一账户的资料编辑、密码和两步验证。设置使用 `SettingSection`、`SettingGroup`、`SettingListItem` 组织标题、分组、字段与说明。采用现有的加载、空态和重试样式，错误反馈放在发生的位置。字段校验放在字段下方，使用 `Field.Error` 与 `useFieldErrors`。通用操作失败走 `showErrorToast`。通知密钥使用掩码输入，留空保留旧值。网络代理地址使用可见文本输入，保存后显示协议、主机和端口。停用并清空地址后保存，可删除原地址及凭据。 [设置字段](../../../web/src/components/Settings/SettingList.tsx) · [通知](../../../web/src/components/Settings/NotificationSection.tsx) · [网络](../../../web/src/components/Settings/NetworkSection.tsx) · [错误反馈](../../../web/src/lib/toast.ts)
- 企业微信的复制入口优先显示服务端保存的公网回调地址，其次显示实例级默认值。配置来自局域网且未提供公网地址时，显示输入与保存入口。验收覆盖带端口的保存与复制、清空后恢复默认值和错误提示。 [通知设置](../../../web/src/components/Settings/NotificationSection.tsx)

## 验收

1. 从真实页面入口操作，用桌面窗口和当前改动有关的宽度验收。首先检查浅色和深色、简中和英语。修改共享主题时补验纸张主题及系统主题切换。迭代时用 `cd web && pnpm dev`，本地后端按仓库命令启动。
2. 布局改动覆盖左栏和右侧独立滚动、带大量标签时的回收站位置、隐藏计数的显现及键盘焦点。打开显示设置后滚动双列笔记，检查弹层锚点。打开、关闭设置时检查原筛选、草稿、滚动和焦点恢复。 [侧栏测试](../../../web/tests/sidebar-row-state.test.tsx) · [页面骨架测试](../../../web/tests/root-layout.test.tsx) · [分页测试](../../../web/tests/paged-memo-list.test.tsx)
3. 编辑改动覆盖输入框展开与收起、富文本和源码切换、中文输入、格式与附件。检查保存后列表和详情、重复点击或失败重试、冲突和刷新恢复。涉及日期时，选历史日期并新建笔记，清除筛选后核对卡片显示首次成功保存的时间。切换为按更新时间排序或修改正文后，再核对同一卡片的创建时间。 [编辑器测试入口](../../../web/src/components/MemoEditor/README.md#testing) · [上海日期测试](../../../web/tests/shanghai-calendar-time.test.ts)
4. 按修改范围在 `web/` 运行 `pnpm lint`、`pnpm test`（迭代时可指定相关测试文件）与 `pnpm build`。`pnpm lint` 按 `tsconfig.json` 检查源码和依赖声明，再运行 Biome。验收记录保留实际测试的页面、主题、窗口和结果，部署交付按项目 Skill 验证。 [仓库命令](../../../AGENTS.md#commands) · [项目开发](../cat-two-development/SKILL.md)
