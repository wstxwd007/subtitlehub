# SubtitleHub v0.2.27 自适应界面

SubtitleHub 使用同一套页面组件和业务状态。窗口宽度决定导航形态，容器可用宽度决定内容列数和详情位置，输入能力决定控件尺寸和悬停反馈。实现参考 HarmonyOS 的窗口断点与分栏布局思路。 [HarmonyOS 页面布局](https://developer.huawei.com/consumer/en/doc/doccenter-multi-device/bpta-multi-device-page-layout/)

## 组件与状态

```mermaid
flowchart TD
  App["App.svelte · API、认证、轮询、筛选与草稿"]
  Shell["AppShell · AdaptiveNavigation"]
  Overview["OverviewPage · 服务状态、StatCard、SectionCard"]
  Search["SearchPage · 媒体工具条、StatCard、SplitView"]
  Tasks["TasksPage · AdaptiveList"]
  Settings["SettingsPage · SplitView、分类导航"]
  App --> Shell
  Shell --> Overview
  Shell --> Search
  Shell --> Tasks
  Shell --> Settings
```

- 应用壳共用一个导航实例、一个品牌和一个主题入口。侧栏偏好沿用容错存储。页面源和服务的完整版本及资源文件不一致时会保留提醒。
- 运行概览的四个数字读取 `overview.counters`，对应当前或最近扫描。字幕源保留搜索、鉴权、链接、文件各段状态和运行时诊断。近期任务读取 `overview.recent_tasks`。
- 字幕搜索在页头提供手动搜索。媒体工具条提供目录和全部媒体、字幕管理、刷新及立即扫描，完整重建位于索引维护。媒体目录与操作卡继续使用现有浏览模型。
- 任务与下载记录由行模型驱动。宽容器显示列式行和详情侧栏，窄容器显示卡片和行内详情。状态按钮显示记录条数，失败影响视频数按 `occurrences` 单列展示。
- 服务设置按字幕源、扫描与匹配、账户与安全分区。分类切换保留表单状态。检测连接位于字幕源分区，保存配置随页头保持可达。配置加载失败时仍可打开账户分区。

## 设计系统

| 文件 | 职责 |
| --- | --- |
| `web/src/design/tokens.css` | 品牌蓝 `#2563EB`、4/8/12/16/24/32px 间距、12px 圆角、44px 触控目标 |
| `web/src/design/themes.css` | 深浅主题、系统主题、背景和语义色 |
| `web/src/design/typography.css` | 系统字体、14px 正文、13px 辅助文字、18px 模块标题、26px 页标题、28–32px 数字 |
| `web/src/design/layout.css` | 窗口和容器规则、分栏、焦点、安全区与触控适配 |
| `web/src/app.css` | 与业务内容相关的媒体卡、证据、输入、状态、对话框样式 |

| 窗口宽度 | 导航与工作区 |
| --- | --- |
| <600 CSS px | 紧凑窗口、底部导航、单栏内容、自动换列的指标 |
| 600–839 CSS px | 72px 紧凑导航，操作可换行 |
| 840–1199 CSS px | 208px 侧栏，可手动折叠。内容按容器条件分栏 |
| 1200–1599 CSS px | 216px 侧栏和 32px 工作区边距 |
| ≥1600 CSS px | 宽工作区、表单阅读宽度限制 |

设置分类达到 760px 容器宽度时与面板并排。媒体目录和内容同时出现时，达到 920px 才并排。记录区域达到 600px 时对齐表格列，达到 1010px 时把打开的详情放到侧栏。网格基础样式提供单栏或自动换列。用文字表达状态，焦点边框有独立可见样式。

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

CI 使用 `npx playwright install --with-deps chromium webkit firefox` 并执行 `adaptive.spec.ts`。截图由 `screenshots.spec.ts` 在实际生产构建上采集，输出位于 `.build/adaptive-ui/screenshots/`。同一浏览器使用固定时间、简体中文、北京时间、稳定的合成数据和减少动效配置。对照基线使用同一脚本，将 v0.2.26 从基线提交单独构建到 `.build/adaptive-ui/baseline-dist/`，运行时设置 `ADAPTIVE_BASELINE=1`。像素差门禁等待人工审图确认。

`fixture.ts` 在 Playwright 中登记请求契约，校验测试写入的来源与 CSRF 头，阻止未登记和外部请求。服务器仅提供环回地址上的构建文件。可另用 `real-auth.spec.ts` 验证临时 Go 进程。它只接受 `127.0.0.1` 上的独立实例，测试使用短期激活码，关闭截图与 trace。实机系统安全区、折叠状态、原生键盘和 iPad Safari 需用设备复核。

## 迁移与回滚

构建前端需要现有 API 与状态模型。源码不含状态迁移，现有 Go、SQLite 和媒体索引代码可沿用。回滚 UI 时以 v0.2.26 提交重新构建前端和同版本服务资源，遵循现有发布流程。

## Candidate R1 视觉证据

截图使用同一批合成媒体和任务数据。场景包含 4 个根目录、185 个视频、500 条已加载任务、长中文片名以及 320×480 的 PNG 海报。每个浏览器有 4 个窗口尺寸、深浅主题和 5 个画面，其中媒体库包括目录视图和长片名海报视图。浏览器版本、系统字体和系统设置须在同一对照中一致。

生成 R1 截图时先运行 `npm run build -- --outDir ../.build/candidate-r1/dist`，设置 `ADAPTIVE_R1_BUILD=1` 后运行 `npm run test:e2e -- screenshots.spec.ts`。本地对照可将冻结提交的产物保存在 `.build/adaptive-ui/adaptive-dist`，设置 `ADAPTIVE_R1_REFERENCE=1`，用同一套截图用例采集。输出分别位于 `.build/candidate-r1/screenshots/adaptive` 和 `.build/candidate-r1/screenshots/before`。

截图审批后，将批准的 PNG 保存到 `web/e2e/visual-baseline/<platform>/<browser>/`，保留截图文件名。设定 `ADAPTIVE_VISUAL_COMPARE=1`，执行 `npm run test:e2e -- screenshots.spec.ts --update-snapshots=none`。缺少批准文件会直接失败，像素有差异时 Playwright 生成差异图和失败记录。采集过程只写证据目录。安装和运行版本、平台与字体需和批准环境一致。
