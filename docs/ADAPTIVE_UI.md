# SubtitleHub v0.2.27 自适应界面

SubtitleHub 使用同一套页面组件和业务状态。窗口宽度决定导航形态，容器可用宽度决定内容列数和详情位置，输入能力决定控件尺寸和悬停反馈。实现参考 HarmonyOS 的窗口断点与分栏布局思路。 [HarmonyOS 页面布局](https://developer.huawei.com/consumer/en/doc/doccenter-multi-device/bpta-multi-device-page-layout/)

## 组件与状态

```mermaid
flowchart TD
  App["App.svelte · API、认证、轮询、筛选与草稿"]
  Shell["AppShell · AdaptiveNavigation"]
  Overview["OverviewPage · 服务状态、StatCard、SectionCard"]
  Search["SearchPage · 媒体工具条、StatCard、SplitView"]
  Tasks["TasksPage · AdaptiveList、AdaptivePagination"]
  Settings["SettingsPage · 横向分类标签"]
  App --> Shell
  Shell --> Overview
  Shell --> Search
  Shell --> Tasks
  Shell --> Settings
```

- 应用壳共用一个导航实例、一个品牌和一个主题入口。侧栏读取 `subtitlehub-sidebar-collapsed` 的既有布尔值，区分自动、手动展开、手动折叠。不可用或非法的存储值回到自动。空间不足时暂时回到紧凑形态，恢复后重新应用偏好。页面源和服务的完整版本及资源文件不一致时会保留提醒。
- 运行概览的四个数字读取 `overview.counters`，对应当前或最近扫描。字幕源保留搜索、鉴权、链接、文件各段状态和运行时诊断。近期任务读取 `overview.recent_tasks`。
- 字幕搜索在页头提供手动搜索。媒体工具条提供目录和全部媒体、字幕管理、刷新及立即扫描，完整重建位于索引维护。媒体目录与操作卡继续使用现有浏览模型。
- 任务与下载记录由行模型驱动。宽容器显示列式行和详情侧栏，窄容器显示卡片和行内详情。处理记录通过 `AdaptivePagination` 展示当前页。状态按钮显示记录条数，失败影响视频数按 `occurrences` 单列展示。
- 服务设置共用一组横向标签。方向键和 Home、End 可切换对应面板，隐藏面板仍保留实例及其表单草稿。字幕源分区保留检测连接，配置页头保留保存，账户分区保留独立的密码和会话操作。配置加载失败时仍可访问账户。

## 设计系统

| 文件 | 职责 |
| --- | --- |
| `web/src/design/tokens.css` | 品牌蓝 `#2563EB`、4/8/12/16/24/32px 间距、12px 圆角、44px 触控目标、动效时间和曲线 |
| `web/src/design/themes.css` | 深浅主题、系统主题、背景和语义色 |
| `web/src/design/typography.css` | 系统字体、14px 正文、13px 辅助文字、18px 模块标题、26px 页标题、28–32px 数字 |
| `web/src/design/layout.css` | 窗口和容器规则、分栏、焦点、安全区与触控适配 |
| `web/src/app.css` | 与业务内容相关的媒体卡、证据、输入、状态、对话框样式 |

| 窗口宽度 | 导航与工作区 |
| --- | --- |
| <600 CSS px | 紧凑窗口、底部导航、单栏内容、自动换列的指标 |
| 600–719 CSS px | 64px 紧凑侧栏，保留长期偏好 |
| 720–839 CSS px | 自动紧凑，可手动切换 64px 与 208px |
| ≥840 CSS px | 自动展开为 208px，尊重手动偏好 |

字幕源排序由 600px 工作区阈值切换单列和双列。媒体目录和内容同时出现时，达到 920px 才并排。记录区域达到 600px 时对齐表格列，达到 1010px 时把打开的详情放到侧栏。状态保留文字，焦点有独立可见样式。

## Motion System

| Token | 作用 |
| --- | --- |
| `--motion-rail` 260ms | 侧栏宽度、工作区起始位置、品牌位置及切换图标同步过渡 |
| `--motion-reveal` 150ms | 导航文字与设置面板显现 |
| `--motion-dialog` 200ms | 目录选择、字幕管理和上传弹窗进出 |
| `--motion-control` 120ms | 按钮与标签的交互反馈 |
| `--motion-theme` 180ms | 主题背景与基础文字过渡 |

使用 `cubic-bezier(0.2, 0.8, 0.2, 1)`。布局过渡只由手动切换启用，断点变化禁用过渡并通过容器查询直接重排。图标使用固定对齐，导航文字和切换按钮有独立过渡。初始化时直接读取偏好及媒体查询。`prefers-reduced-motion` 将所有动效时长归零，保留业务行为。

## Adaptive Pagination

处理记录按已加载记录、最近扫描范围、状态筛选、开始时间倒序、分页的顺序处理。排序相同时间保留服务返回顺序。统计来自时间范围内的全部已加载记录，分页只截取当前页 DOM。已加载数、筛选数、显示范围、失败记录数和受影响视频数分别展示。下载记录保持原有展示和详情。

每页 20、50、100 条，使用 `subtitlehub-task-page-size` 保存。修改范围、状态、每页条数及概览定向导航会回到第一页。刷新优先保留页码，必要时夹到新的末页。翻页焦点回到处理记录标题，主题、侧栏和窗口变化保持当前页。宽工作区显示五个数字页码，平板最多三个，紧凑布局显示上一页、下一页和当前页。媒体库继续使用原有电影及剧集分页。

## 本地复现

使用 Node 24。后端门禁需要带 CGO 和 SQLite 开发库的 Go 1.26.x Linux 环境。

```sh
make verify
CGO_ENABLED=1 go test -race ./...
cd web
npm audit --audit-level=high
npx playwright install chromium webkit firefox
VITE_APP_VERSION=0.2.27 npm run build
VITE_APP_VERSION=0.2.27 npm run test:e2e -- adaptive.spec.ts screenshots.spec.ts
```

Candidate Verify 使用 `npx playwright install --with-deps chromium webkit firefox`，执行 `adaptive.spec.ts`、`candidate-r2.spec.ts` 和 `motion-r2.spec.ts`。截图由 `screenshots.spec.ts` 在实际生产构建上采集。同一浏览器使用固定时间、简体中文、北京时间、稳定的合成数据和减少动效配置。动效用例例外，开启正常动效并在真实浏览器逐帧记录位置及透明度。

`fixture.ts` 在 Playwright 中登记请求契约，校验测试写入的来源与 CSRF 头，阻止未登记和外部请求。服务器仅提供环回地址上的构建文件。可另用 `real-auth.spec.ts` 验证临时 Go 进程。它只接受 `127.0.0.1` 上的独立实例，测试使用短期激活码，关闭截图与 trace。实机系统安全区、折叠状态、原生键盘和 iPad Safari 需用设备复核。

## 迁移与回滚

构建前端需要现有 API 与状态模型。源码不含状态迁移，现有 Go、SQLite 和媒体索引代码可沿用。回滚 UI 时以 v0.2.26 提交重新构建前端和同版本服务资源，遵循现有发布流程。

## Candidate R1 视觉证据

截图使用同一批合成媒体和任务数据。场景包含 4 个根目录、185 个视频、500 条已加载任务、长中文片名以及 320×480 的 PNG 海报。每个浏览器有 4 个窗口尺寸、深浅主题和 5 个画面，其中媒体库包括目录视图和长片名海报视图。浏览器版本、系统字体和系统设置须在同一对照中一致。

生成 R1 截图时先运行 `npm run build -- --outDir ../.build/candidate-r1/dist`，设置 `ADAPTIVE_R1_BUILD=1` 后运行 `npm run test:e2e -- screenshots.spec.ts`。本地对照可将冻结提交的产物保存在 `.build/adaptive-ui/adaptive-dist`，设置 `ADAPTIVE_R1_REFERENCE=1`，用同一套截图用例采集。输出分别位于 `.build/candidate-r1/screenshots/adaptive` 和 `.build/candidate-r1/screenshots/before`。

截图审批后，将批准的 PNG 保存到 `web/e2e/visual-baseline/<platform>/<browser>/`，保留截图文件名。设定 `ADAPTIVE_VISUAL_COMPARE=1`，执行 `npm run test:e2e -- screenshots.spec.ts --update-snapshots=none`。缺少批准文件会直接失败，像素有差异时 Playwright 生成差异图和失败记录。采集过程只写证据目录。安装和运行版本、平台与字体需和批准环境一致。

## Candidate R2 证据

构建到 `.build/candidate-r2/dist` 后设置 `ADAPTIVE_R2_BUILD=1`，运行 `adaptive.spec.ts candidate-r2.spec.ts motion-r2.spec.ts screenshots.spec.ts`。主矩阵和侧栏、设置、分页的重点截图分别输出到 `screenshots/adaptive` 和 `screenshots/r2-details`。侧栏动效在 Playwright 输出录屏，并在 `motion` 保存逐帧尺寸、工作区位置与标签透明度，用于检查同步移动和中途反向。分页用例采用明确区分 287 条失败记录、434 个受影响视频和 213 条成功记录的 500 条合成数据。

## Candidate R3 应用壳与显示偏好

桌面侧栏承载左上品牌、同一个主导航和左下版本入口。唯一的侧栏伸缩按钮贴在品牌行的右侧分界，随网格边界水平移动。工作区头部显示页面上下文，以及服务连接、主题、已知运行异常和账户。业务内容在 `#main-content` 内滚动。手机保持同一个导航节点并将其放到底部，版本详情从账户菜单进入。

208/64px 是 100% 应用内缩放时的轨宽。手动切换仅过渡共享网格的列宽，工作区起点直接由该列决定。品牌与导航图标锚在侧栏左边，受行宽约束的标签独立淡入淡出。侧栏保留纵向滚动，导航本身限制横向溢出。保持 260ms 和原曲线，便于比较实录与 R2。断点变化和缩放直接重排。减少动态效果沿用系统选择。

账户 → 界面偏好包含应用内缩放、显示密度、侧栏和主题。由根字体、相对尺寸和容器查询共同改变布局。小屏保持至少 44 CSS px 的可触控操作。浏览器原生缩放独立生效。版本化的 `subtitlehub-view-preferences-v1` 仅保存四项显示偏好，兼容原主题和侧栏键。同一浏览器同一来源的其它标签页通过 storage 事件同步，独立设备各自保存。重置只更新显示偏好。

连接状态来自既有概览接口。前端合并同一会话的重入请求，隐藏页面暂停状态定时查询和媒体刷新轮询，恢复时重新取样。暂时失联时显示上次成功响应和过期状态。异常入口只显示接口已有证据的当前异常。退出、密码变更和会话失效回收前端会话并清除账号范围的内存草稿。

下载记录复用任务分页控件。按已加载的下载时间倒序后分页，20、50、100 条偏好独立保存，刷新时对减少后的页数夹紧。媒体视图保持原有分页机制。

如需审核，在同一数据与浏览器环境运行 `r3-performance.spec.ts` 对照 R2 与 R3，使用 `visual-r3.spec.ts` 采集关键画面。原有像素比较仅在候选图经人工批准后启用。
