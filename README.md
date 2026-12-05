# SubtitleHub

> Docker Hub 镜像仓库 Overview 专用说明：[docs/DOCKER_HUB_OVERVIEW.md](docs/DOCKER_HUB_OVERVIEW.md)。可将该文件内容粘贴到 Docker Hub 仓库的 Overview / Full description。

SubtitleHub 是一个面向 NAS 的自托管字幕聚合与自动管理服务。它读取已挂载的电影、电视剧和动漫目录，识别现有外挂/可选择的内嵌字幕，并通过 SubHD、ASSRT 或 OpenSubtitles 搜索、评分和保存中文字幕。

当前开发目标为 **v0.2.27 Candidate R1**。源码版本和候选流程见 [Docker Hub 发布规则](docs/DOCKER_HUB.md)。

## v0.2.27 Adaptive UI

- 运行概览、字幕搜索、任务记录和服务设置按窗口与内容宽度自适应。验收方法和组件关系见 [自适应界面设计规范](docs/ADAPTIVE_UI.md)。

## v0.2.24 BDMV 逻辑电影与匹配证据收口

- 一张 BDMV 原盘只产生一部逻辑电影；MPLS 按原始 PlayItem 顺序和 45kHz IN/OUT 时间计算片长，不拼接文件。
- 两个不同版本时长接近（最长 5% 或 120 秒内）时必须手动确认主播放列表。选择持久化；播放列表/片段变化后重新确认。
- 电影级字幕保存到外层电影目录；根目录直接为 BDMV 时不访问其父目录。多片段或无法证明完整单文件时禁用 MovieHash。
- PGS 仅显示图像字幕；und 不推断中文，多片段按所有片段可信元数据保守确认。
- 新失败任务保留身份等级、片源适配与证据；历史评分不会转换为 Grade。
- StateVersion=12 保持不变，mediaIndexVersion=6、mediaIdentityVersion=3；v5 媒体索引自动安全重建，普通视频的有效重型缓存继续复用。
- 使用、安全边界及回滚见 [BDMV 说明](docs/BDMV.md)。

### 保留的身份与片源分层判定

- 将候选拆分为身份证据 Grade（S/A/B/C/Reject）、片源适配级别和字幕偏好/质量；legacy score 仅保留兼容，不参与主排序或自动下载资格。
- 最终顺序为 Grade → 同等级 MovieHash → Release Level → Quality → Rating → DownloadCount → Provider priority → 稳定原始顺序；移除 ASSRT 固定“中文站点 +5”。
- 新增 minimum_match_grade（默认 A）；旧配置按 minimum_score 兼容映射，保存后维持 S90/A70/B50/C1 旧字段，不由分数生成候选 Grade。
- 电影 exact ID 不被年份差异直接排除；剧集年份差异仅作诊断，季/集与同层 ID 冲突保持硬排除。跨身份层级保持 unknown。
- 自动扫描、一键下载与 fallback 共用统一资格 helper；明确 Edition/Source family 冲突不自动选择，mixed 可 fallback，Provider 隔离、最多三次尝试和时间轴粗校验保持不变。
- 搜索 UI 以等级和片源状态为主视觉；详情消费结构化证据，手动保存按身份/等级/版本差异确认。新历史保存证据快照，旧历史显示“历史评分”，不反推等级。
- 不升级依赖；SQLite 设置和历史保持向后兼容，无需删除 /data。


以下为历史版本记录，当前行为以上述 v0.2.24 规则为准。

## v0.2.22 全宽工作区与响应式界面收口

- Desktop Workspace 不再受全局 1500px 容器限制，Overview、Search、Tasks 与 Settings 外层面板会使用 Sidebar 之外的完整可用宽度。
- Desktop Sidebar 支持 248px 展开与 72px 折叠，用户选择安全保存在浏览器本地；窄桌面自动使用紧凑侧栏，手机端继续使用独立底部导航。
- Overview 大尺寸宣传 Hero 收口为紧凑蓝紫色运行状态条，保留运行时长与上次扫描，同时让 KPI 和字幕源状态更多进入首屏。
- 移动端同步优化状态条、safe-area 底部导航、触控标签和页面底部间距；360px、390px、430px 均保持无横向溢出。
- Provider、matcher、MinimumScore、MovieHash、媒体扫描、SQLite 与媒体索引均不变；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.21 Provider 熔断恢复与状态可观测性

- TLS 证书异常、DNS、超时及连接拒绝/重置会进入现有 Provider circuit；TLS 默认暂停 10 分钟，短网络故障默认暂停 90 秒，429 继续遵守 `Retry-After`。
- 冷却期内普通搜索和下载跳过已知故障来源，其他 Provider 继续工作；手动“检测”始终真实访问上游，成功后立即恢复并清除 circuit。
- Provider 状态在进程内记录最近成功/失败、当前故障持续时间、预计重试时间和连续失败次数，管理页以一行轻量提示展示。
- Cooldown 到期只恢复请求资格；连续故障起点和次数会保留到下一次真实成功，过期的预计重试时间不会继续暴露。
- 不持久化 circuit、不增加后台轮询；matcher、评分、MinimumScore、Provider 顺序/fallback、媒体扫描及数据版本均保持不变。

## v0.2.20 Provider 网络诊断与界面收口

- 字幕源常见 TLS、DNS、连接拒绝/重置和超时错误会转换为安全、可操作的中文诊断；HTTP、鉴权、限流和 Provider 专有流程保持原语义。
- 单独检测字幕源时优先显示具体搜索错误，正常状态和仅待真实下载验证状态不会误报失败；底层错误继续保留在服务日志中。
- Provider 长错误可在桌面和手机端换行，不会覆盖状态标签；不增加大型详情弹窗。
- 低置信摘要自然区分全部、部分或没有明确身份冲突，只有“疑似错片”短语使用轻度红色强调。
- 折叠按钮保留更柔和的键盘 focus 提示；matcher、评分、MinimumScore、Provider 顺序/fallback 和数据格式均不变。

## v0.2.18 英文标题功能词误匹配修复

- 标题相似度仅由实质 token 驱动；`the`、`and`、`of` 等常见英文功能词不会再单独产生标题相似证据或加分。
- 完全一致标题、包含实质词的英文部分标题、中文标题以及 `It`、`Up` 等短标题保持可匹配。
- `identity_fit.title` 与评分原因使用同一判定；不修改评分权重、MinimumScore、Provider 顺序、MovieHash、Release Fit、Edition 或时间轴逻辑。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2 均保持不变。

## v0.2.17 搜索证据语义与弱身份候选解释

- `match_method` 只说明 Provider 如何检索到候选：MovieHash 命中、IMDb 检索、TMDB 检索或标题检索，不再把 title query 表述为“标题匹配”。
- matcher 的真实标题、同层 IMDb/TMDB、年份和季集判断通过 `identity_fit` 独立输出，并与现有评分和原因共用同一判定。
- 标题 token 零交集显示“片名无直接相似证据”，缺失信息保持 unknown；手动搜索仍展示低分候选，现有分值、排序与 MinimumScore 不变。
- 不新增持久化字段或网络查询；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.16 Edition / Cut 片源版本适配

- matcher 在真实视频路径和 Provider 已有 release/file name/title 文本中保守识别 Extended、Director's Cut、Theatrical、Unrated、Uncut、Final Cut、Ultimate Cut 与 Special Edition。
- Edition 一致 `+4`、明确冲突 `-10`、缺失中性；强身份冲突抑制正向奖励，负向 Edition 冲突继续生效，MovieHash、MinimumScore 与 Provider fallback 不变。
- 搜索 API 的结构化 `release_fit` 增加 `edition`，前端显示“版本一致”或“剪辑版本不同”；旧响应缺少该字段时保持兼容并不显示标签。
- 不新增网络请求或持久化字段；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.15 字幕时间轴粗校验与候选 Fallback

- 自动候选在完成解压、编码归一和文本字幕处理后、原子写入媒体目录前执行时间轴粗校验；支持 SRT、ASS、SSA、VTT。
- 校验直接使用媒体索引已有的 Duration，不再次运行 ffprobe。只有字幕最后有效 cue 明显超过 `视频时长 + max(60 秒, 5%)` 才 reject。
- reject 只淘汰当前候选，并继续按现有质量顺序尝试同 Provider 或其他 Provider 的合格候选；`minimum_score` 不变。
- Duration 缺失、不支持格式、无法可靠解析或字幕结束较早均保持 neutral；手动点选字幕与本地上传行为不变。
- `SUBTITLE_TIMELINE_CHECK` 记录 pass/reject/unknown、视频时长、字幕首尾和 cue 数，便于在 NAS 上观察真实数据。pass 只表示未发现明显时长冲突，不代表字幕精确同步。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需迁移 SQLite 或重建索引。

## v0.2.14 大媒体库扫描与索引韧性

- 视频 Duration 与内嵌字幕轨合并为一次 ffprobe，按真实视频路径、大小和 mtime 持久复用；视频变化时同时失效 ffprobe 与 MovieHash cache，NFO、字幕或封面变化不会触发重型二进制缓存重算。
- 重叠 MediaRoots 只遍历最上层有效根，同一视频只进入索引一次；移除仍被父根覆盖的冗余子根不会删除或重建媒体。
- media-index 继续使用原子写入，并对截断 JSON、版本不兼容、核心字段缺失和孤立签名输出 `MEDIA_INDEX_INVALID action=rebuild` 后安全重建。
- `MEDIA_SCAN_RESULT` 增加耗时，`MEDIA_SCAN_PERF` 汇总有效 roots、文件数、ffprobe 运行/复用/失效和 MovieHash 失效数量；不输出逐文件复用日志。
- Duration 仅作为基础媒体元数据，不参与字幕评分。状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.13 质量优先排序与匹配证据

- 手动搜索和自动下载统一按强身份有效性、MovieHash、匹配分、Release Fit、评分与下载量排序；SearchOrder / DownloadOrder 只在质量完全相同时作为最终偏好。
- `minimum_score` 仍只过滤自动下载资格，MovieHash 不加分也不能绕过门槛；高分候选下载失败后按已排序的合格候选继续 fallback。
- 搜索 API 返回结构化 `release_fit`，区分 Source、Resolution、Release Group 的一致、同族、冲突和未知状态；前端直接显示简洁证据标签，不解析中文评分原因。
- 自动下载选择与降级日志记录候选来源、分数、命中方式、片源证据、门槛和排名。状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.12 剧集身份分层与 MovieHash 命中证据

- 单集搜索在运行时分别保留 `tvshow.nfo` 的系列 IMDb/TMDB ID 与单集 NFO 的 episode ID；只有同层 ID 才参与一致/冲突评分，无法确认层级时保持中性。
- OpenSubtitles 结果保留实际命中方式 `moviehash`、`imdb`、`tmdb` 或 `title`。剧集依次尝试 MovieHash、单集 ID、系列 ID 和标题，任一策略非空仍立即短路。
- MovieHash 精确命中作为独立排序证据，不额外增加巨大分数、不绕过 `minimum_score`；明确 IMDb/TMDB、年份或季集冲突仍优先判无效。
- 身份分层与命中方式只存在于运行时搜索请求/结果，不写入 SQLite 或媒体索引。状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.11 MovieHash 优先命中与发布组适配

- OpenSubtitles 在请求具有 MovieHash 时先按具体视频文件查询；空结果继续依次回退 IMDb、TMDB 和标题策略，各身份条件仍保持独立。
- matcher 保守识别 Scene/P2P 尾部发布组与动漫开头方括号发布组，并过滤分辨率、片源、编码、语言和 CRC 等技术标签。
- 发布组一致 `+4`、明确不同 `-2`、缺失中性；它与 Source/Resolution 共用 `releaseFit` 和 100 分同分排序，强媒体身份冲突仍禁止正向补偿。
- Release Group 仅从真实视频路径和 Provider 已有 release/file name/title 文本中运行时解析，不写入 SQLite 或媒体索引。状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.10 长期运行稳定性

- 字幕归档处理增加条目、候选、解压总量、临时目录、命令输出和超时上限；ZIP 改为单遍择优，不再同时保留全部候选正文。
- 扫描期间的高频任务、下载、MovieHash 和退避状态在单次扫描结束或取消时统一落盘，减少 SQLite 单行 JSON 全量重写。
- 媒体根短暂离线或不可读时保留上一次可信索引与相关缓存；用户从配置中移除根目录时仍正常清理。
- `/data/downloads` 仅保留仍被最近 500 条下载历史引用的普通文件，启动和新保存后清理孤立文件，不使用常驻清理任务。
- 媒体快照在读锁内完成深拷贝；前端剧集与目录分组改为线性追加，避免大媒体库中的二次方数组复制。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2、Provider/评分/扫描业务语义和 v0.2.9 Docker 构建架构均保持不变。

## v0.2.9 构建优化

- 官方 Dockerfile 继续独立执行前端检查/测试/生产构建、Go test/vet/build，但改用 BuildKit npm 下载缓存和 Go build cache，减少 NAS 重复编译与下载。
- `APP_VERSION` 延后到真正依赖版本的 Vite build、Go ldflags 和 OCI label；仅修改版本号不会再使 npm、编译工具链或 runtime 依赖安装层失效。
- Docker build context 排除源码包自带的 embedded dist；镜像中的 Go embed 只接收本次 web-builder 生成的 production bundle，源码包仍保留可独立使用的正式 bundle。
- 普通候选构建默认复用 Docker cache；`make docker-cold` 才执行显式 `--no-cache` 冷验证。另提供可选的 `sh scripts/docker-fast.sh` NAS/local 加速路径：先用固定 Node 24 + Go 1.26 Builder 生成当前 production bundle 和 CGO 二进制，再由 classic builder 只组装 runtime image；有 make 的开发环境可使用等价的 `make docker-fast` 转发入口。
- `docker-fast` 不是正式验证门禁，必须先在同一源码 revision 成功执行 `make verify`。官方 Dockerfile、`make verify` 和源码包均不依赖该 Builder。
- 本版不修改业务功能和依赖；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## v0.2.8 功能

- Source 以精确值进入媒体索引和评分：`webdl`、`webrip`、`bluray`、`bdrip`、`remux`、`hdtv`、`dvdrip`，并兼容常见空格、连字符和大小写写法。
- 精确 Source `+5`，同 family 的不同 Source `+2`，明确 family 冲突 `-8`；复合 REMUX 保留底层 BluRay/Web family，不会把 BluRay REMUX 与 WebDL REMUX 误判为精确一致。
- 媒体索引升级到 v5、媒体身份版本升级到 2；旧 v4 索引自动重建，SQLite 状态版本仍为 12，配置和字幕文件无需迁移。
- 清理已从媒体索引消失的视频 MovieHash 缓存；Provider 配置替换和服务关闭会释放空闲 HTTP 连接，关闭时取消并等待后台任务。
- 删除未使用的缓存子目录、清理 ticker、Provider 旧 `order` fallback 和不再支持版本的状态迁移代码。
- 保持 MovieHash、强身份冲突保护、Resolution `+3/-4`、`minimum_score` 自动下载资格与 Provider `download_order` 下载顺序语义不变。

## v0.2.6 功能

- 使用 OpenSubtitles 标准 MovieHash 算法读取视频首尾各 64 KiB，并将结果正式带入扫描自动下载、媒体库一键下载和具体媒体手动搜索。
- MovieHash 按真实视频路径、文件大小和纳秒级 mtime 持久化到现有 SQLite 状态；视频未变化时直接复用，变化时自动失效重算。
- MovieHash 计算失败只会记录脱敏诊断并继续原有 IMDb、TMDB 和标题搜索；SubHD、ASSRT 与 Provider 失败隔离保持不变。
- 状态结构升级到 v12；旧数据库无需清空，MovieHash 缓存会自动初始化。

## v0.2.5 修复

- 自动下载先按 `minimum_score` 筛除不合格候选，再按已配置的 Provider 下载顺序尝试合格候选；低分的高优先级来源不会阻塞后续高分来源。
- 首选合格来源下载失败后继续向其他合格候选 fallback；不会因失败而降低自动下载最低分。

## v0.2.4 优化

- 任务记录和下载记录在 760 px 及以下改为纵向卡片；长路径收进“查看详情”，扫描统计优先显示结构化指标，360～430 px 不再把结果列压成逐字竖排。
- 任务类型统一为字幕扫描、自动字幕下载、手动字幕下载和本地字幕上传；批量上传存在成功与失败/未匹配项时记录为“部分完成”，并可单独筛选。
- 扫描任务新增向后兼容的 `summary` 与 `targets` 字段，旧任务仍按原 `message` 展示；扫描根目录在主界面显示为“范围：N 个媒体目录”。
- 媒体发现新增 `.rmvb`、`.rm`、`.mpg`、`.mpeg`，扩展名不区分大小写；RMVB 的外挂字幕关联、增量复用、索引重载和媒体操作均有端到端测试。
- 公共 API 的必需集合统一为空数组 `[]`，前端在 API 边界集中归一化旧数据；单个媒体或任务卡异常会显示局部兜底，并将脱敏诊断写入容器日志，不再拖垮整页。
- 发布验证统一为 `make verify`，执行 Svelte 检查、前端测试与构建、Go 测试和 `go vet`；源码打包完成后输出文件名、大小和 SHA-256。
- 保留媒体索引 v4、真实视频 `path` 操作锚点及 `MEDIA_BROWSER_*` 诊断链路；本版不重写已经稳定的媒体浏览架构。
- `.vob` 暂不加入普通视频白名单。完整 `VIDEO_TS` 需要先识别 DVD 主标题，不能把每个 VOB 当成独立影片；BDMV 多流主节目选择同样留待专门实现。

## v0.2.3 修复

- 已通过 v0.2.2 自动诊断日志确认：目录索引、筛选、媒体实体和分组均正确，真正丢卡发生在浏览器最终渲染阶段。
- 修复无字幕影片的 `subtitles` 在增量复用后从空数组退化为 `null`，导致页面读取 `.length/.map()` 后中断操作卡渲染的问题；这正是“缺中文字幕影片打不开、有字幕影片正常”的根因。
- 后端在加载缓存、克隆复用、保存索引和返回 API 时统一保证 `subtitles: []`；前端同时归一化历史 `null`，形成双重保护。
- 现有媒体索引和数据库可以直接保留，无需清空 `/data`，也不要求完整重建；升级后刷新页面即可读取规范化结果。

## v0.2.2 功能

- 以真实视频 `path` 作为唯一可操作媒体实体。当前目录范围、筛选、电影操作卡和每集操作行都从实际视频路径生成；后端 `directory_path` 只保留为展示/诊断元数据，不再拥有过滤操作卡的权限。
- 文件夹只负责导航：普通电影锚定视频所在目录，`BDMV/STREAM` 与 `VIDEO_TS` 从真实路径折叠到影片目录，`Season 01`、`S01`、`第1季` 等技术层折叠到剧目目录；电视剧和动漫仍按 `series_key` 汇总，但下载、上传、忽略和字幕删除始终作用于具体视频路径。
- 媒体索引升级到 v4，旧 `media-index.json` 自动失效并完整重建；媒体身份算法版本进入文件签名，未来目录/剧集推导变化也不会继续复用结构过时的 `MediaItem`。
- 媒体浏览增加低噪声关联诊断日志。每次点击目录自动记录 `MEDIA_BROWSER_NAV → API → STATE → RENDER`；只有出现视频已命中但操作实体/DOM 卡片缺失时，才输出候选视频的路径、旧目录字段、实际锚点和剧集标识。
- 字幕管理移入电影、单集和整剧操作卡，并保留当前目录的“批量字幕管理”辅助入口；删除独立主菜单，避免管理清单脱离实际媒体上下文。
- 字幕清单显示外挂字幕来源、语言、格式、大小、检测依据和下载匹配分，支持按低评分、SubtitleHub 管理、本地上传、评分未知及中文字幕筛选。
- 支持单个或批量删除外挂字幕。后端只接受当前媒体索引中与视频精确关联、位于已配置媒体根目录且不是符号链接的同名字幕；IDX/SUB 配对删除，下载历史保留并标记为已删除。
- 新下载和本地上传会保存视频路径、来源与评分。可从旧成功任务推断的历史评分会补充展示；无法确认的旧字幕明确标为“评分未知”，不会被低评分批量选择。
- 状态结构升级到 v11；原 Provider、媒体目录、任务和下载历史均可保留，不需要清空 `/data`。

同时保留 v0.2.0 的媒体浏览架构修复：

- 重建媒体浏览模型：目录节点与电影/整剧实体彻底分离；点击单影片或整剧时携带稳定 `media_id` 直接打开实体，不再根据 `directory_path` 猜测叶子目录。
- 媒体索引升级到 v2，为视频和逻辑媒体实体生成稳定 ID；旧媒体索引自动失效并重建，不把历史派生字段继续带进页面。
- 每次导航只生成一个不可变页面模型，顶部统计、筛选数字、目录节点、分页和操作卡在同一次计算中提交；删除多段 Svelte 响应式别名造成的局部旧值。
- 影片结果区使用明确的 keyed 导航事务，修复“顶部总数 1、筛选全部仍为 108、操作卡为空”的撕裂状态。
- 电视剧/动漫展开改用浏览器原生 `details/summary`，删除独立 `expandedSeries` 映射；点击箭头可可靠展开具体剧集，忽略与上传仍按整部剧生效。
- 增加录屏对应的 108 部外语电影 → 1 部缺中文字幕 → BDMV 深层影片完整导航测试，以及整剧原生展开结构测试。

同时保留 v0.1.18 的概览与任务记录修复：

- 管理 API 的任务、下载和概览最近任务在没有记录时固定返回 `[]`，不再返回会让前端读取 `.length` 失败的 `null`。
- 前端同时对概览、任务和下载响应做空值归一化，修复运行概览长期骨架屏、侧栏一直“正在连接”和任务页下载记录长期“刷新中”。
- 任务/下载历史继续持久化在原 `/data/subtitlehub.db`，升级不会清空；新增跨重启回归测试。
- 空任务页明确说明：“刷新变更”只维护媒体索引；点击“立即扫描”或执行字幕下载后才会产生任务与下载记录。

同时保留 v0.1.17 的媒体目录与移动端修复：

- 按实际录屏场景重构媒体目录派生链：统计、状态筛选、子目录和最终操作卡统一由 `mediaScopeItems` 的单一纯函数产生，修复 BDMV/STREAM 深层影片在“缺中文字幕 + 仅手动”条件下进入叶子目录后只剩面包屑的问题。
- 手机影片操作区固定跨越整张卡片并使用 2×2 网格；删除后置 `grid-column: auto` 覆盖，修复 360～430 px 宽度下按钮被塞入 64 px 海报列而逐字竖排。
- 前端与服务端同时校验版本号和嵌入式 JS 资源指纹；手机与 PC 均显示版本，若镜像运行的 bundle 与浏览器页面不一致，会显示全局警告和重新载入按钮。
- Docker 镜像增加 OCI 版本标签，构建说明默认使用全新目录和 `--no-cache`，便于确认实际运行的是本次源代码而非旧镜像层。
- 增加录屏完整路径、筛选结构一致性、多影片导航、整剧聚合、资源指纹与缓存响应回归测试；清理旧叶子目录的多路派生和重复移动端覆盖规则。

同时保留 v0.1.16 的目录与缓存修复：

- 根治“缺中文字幕”筛选进入影片目录后操作卡消失：顶部命中数和叶子操作卡现在共同从当前目录的原始媒体范围派生，不再经过全库 unit key/path 的第二次交集。
- 华语电影、额外仅手动目录等 `manual_only` 项与普通影片使用完全相同的缺失筛选链；缺字幕时仍显示一键下载、手动选择、上传和忽略操作。
- 目录树只决定继续下钻还是显示叶子；单片、`BDMV/STREAM`、电视剧/动漫整剧和多影片目录分别保留正确行为。
- 清理 v0.1.15 临时叶子补丁、重复路径标准化/包含/面包屑函数及未使用的目录状态字段，改为单一可测试模块。
- HTML 入口改为禁止缓存，哈希资源继续长期缓存；Docker 将版本号注入前端构建缓存键，页面与服务版本不一致时会直接显示两个版本，避免误用旧前端。
- 删除早期未启用的管理账号/密码哈希配置和校验死代码；这不涉及 OpenSubtitles 用户名密码等 Provider 凭据。

同时保留 v0.1.14 的 Provider 精简与中文字幕统计口径：

- 删除旧“目录导入（兼容功能）”及 `/data/imports` Provider；本地字幕统一从媒体卡片或剧集卡片直接上传，旧数据库中的目录导入配置会在升级时安全忽略。
- 所有 Provider 配置卡默认折叠，仅在点击“编辑”时展开；SubHD、ASSRT、OpenSubtitles 默认来源也支持删除，删除后从搜索/下载顺序和运行时 Provider 列表中同步移除，并可通过“添加字幕源”重新添加兼容端点。
- 内嵌检测开启且工作正常时，统计使用“有中文字幕/缺中文字幕”，外挂或可选择的内嵌中文字幕任意一个存在即算有；检测关闭或不可用时自动退化为“已有外挂中文/缺外挂中文”，明确显示“内嵌未检测”，不会把未知误报成确定缺失。

同时保留 v0.1.13 的持久化索引、增量扫描和浏览器上传能力：

- “缺外挂中文”统一为“缺中文字幕”：只有外挂中文字幕和可选择的内嵌中文字幕都不存在时才计入；任意一种存在即视为已有中文字幕。目录卡、剧集汇总、筛选按钮、状态色和后端 `missing_chinese` 使用相同口径。

- 媒体目录改为持久化索引：`GET /api/admin/media` 只返回最近一次成功快照，不再让手机请求同步等待完整目录遍历；首次建立或刷新目录在后台执行并显示发现、处理、新增、变更、复用和删除进度。
- “刷新目录”改为“刷新变更”，只重新读取新增或发生变化的视频、NFO、海报和字幕；另保留需要确认的“完整重建”入口。刷新异常时继续显示上次索引，不再清空列表或卡死骨架屏。
- 定时扫描使用持久化视频签名和尝试记录：只为新增、变化或到期重试的视频访问字幕源。未找到、低分或下载失败按 6 / 12 / 24 小时退避，避免每小时重复请求并生成相同错误任务。
- 顶部“立即扫描”明确作为人工强制检查，会忽略自动重试等待时间；概览“本次实际处理”只统计本轮真正访问字幕源的视频，不累计全库文件数。
- 电影和单集支持浏览器直接上传 SRT/ASS/SSA/VTT/SUB/ZIP/RAR/7z，不再需要先把文件复制进 `/data/imports`；上传后校验格式、转换 UTF-8、按所选语言规范命名并写到视频旁。
- 电视剧和动漫卡片支持整部剧批量上传：可多选字幕或上传 ZIP，按 `SxxExx`、`Exx`、`第 N 集`、动漫 `- N` 等标记匹配对应视频；未匹配文件逐项反馈，不会错误落盘。
- 上传、手动下载和忽略操作会立即修补内存索引并保留当前文件夹、筛选、分页和剧集展开位置，后台再核对持久化索引。

同时完整保留 v0.1.11 的搜索状态机、Provider 管理、OpenSubtitles HTTP/2、SubHD、内嵌字幕检测和按剧忽略等修复：

- 统一搜索 API 永远返回数组/对象而不是 `null`；前端使用完整搜索状态机，0 个结果、Provider 部分失败、超时或解析异常都能正确结束“搜索中”。
- OpenSubtitles 优先 MovieHash，再按电影或剧集身份层级回退 IMDb、TMDB 和标题，并覆盖 `zh-cn`、`ze`、`zh-tw`；手动页保留低分候选，最低分只约束自动下载。
- Provider 支持独立搜索/下载偏好、拖动或上下移动、单独检测；偏好顺序只在候选质量完全相同时生效。SubHD 可配置主/备用地址、Cookie、请求间隔、超时和冷却。
- 自定义 Provider 可编辑“显示名称”，稳定 ID 与协议类型不会随改名变化；任务和下载历史保存名称快照。
- 媒体统计随当前文件夹/子目录变化；任务页区分记录条数与受影响视频数，概览失败卡可解释最近一次扫描中的全部失败。
- OpenSubtitles 恢复 Go 标准 HTTP Transport，由 TLS ALPN 自动协商 HTTP/2 或 HTTP/1.1；移除会导致 h2 响应被 h1 解析器读取的手工 `TLSNextProto`/禁用 HTTP2 配置。
- OpenSubtitles 协议协商故障在页面显示为简洁提示，完整底层错误只写入安全诊断日志；媒体筛选说明移到按钮上方，与左侧输入框说明对齐。
- 新增 `SubHD Web` 字幕源：解析当前公开搜索/详情/下载网页流程，支持主地址和备用地址自动切换、可选 Cookie、单并发、2～60 秒请求间隔及失败冷却；遇到验证码会停止并提示，不绕过站点验证。
- 字幕源改为可管理列表：ASSRT、OpenSubtitles 和 SubHD 兼容来源可新增、编辑、停用或删除；搜索顺序与自动下载顺序独立配置。
- 自动下载先尝试最高质量的合格候选，失败、限流或熔断后按统一质量顺序继续 fallback；完全同质候选才使用下载来源偏好。
- ASSRT 搜索和详情同时兼容 `sub.subs` 为数组或单个对象，修复单条结果触发 `cannot unmarshal object` 的解析失败。
- OpenSubtitles 请求补齐与成功 curl 一致的请求头，使用独立标准客户端自动协商 HTTP/2/HTTP/1.1、401 自动重新登录一次，并记录不含密钥、密码、JWT 或临时下载链接的分段诊断日志。
- 字幕搜索无论成功、部分失败、超时或报错都会结束加载状态；失败时按钮改为“搜索失败”并保留具体上游原因。
- 概览扫描卡跳转任务记录时携带本次扫描 ID 和状态筛选；失败计数对应逐视频任务行，不再用一条合并任务代表多部视频。
- 媒体统计按当前文件夹实时计算；只有选择“全部目录”时才显示全库数量。
- 可选使用 `ffprobe` 识别 MKV/MP4 中可选择的内嵌中文字幕轨；烧录字幕不做昂贵且不可靠的 OCR 检测。
- 新增“手动忽略”：电影按单片忽略，电视剧和动漫按整部剧忽略/恢复；忽略内容不计入媒体统计，也不参与自动扫描。
- Docker 运行镜像加入 `ffmpeg/ffprobe`；健康检查继续跟随容器内 `SUBTITLEHUB_LISTEN`，默认宿主机映射仍为 `19036:80`。

同时保留此前版本的分段下载诊断、字幕检测依据、页面位置恢复、实时统计和目录浏览能力：

- 自动匹配不再只下载评分第一名：首选结果失败后继续尝试同源备用结果，再自动降级到下一个已启用来源。
- OpenSubtitles 下载阶段对 502/503/504 按 1、3、8 秒退避重试；连续失败后熔断约 90 秒，熔断期间不再重复搜索或请求其下载接口。
- HTTP 429 单独读取 `Retry-After`，在限制解除前暂停对应字幕源，不进行立即重试。
- OpenSubtitles 配置分为两级：API Key 提供搜索；自动下载必须同时填写用户名和密码并取得 Bearer Token。
- 字幕源状态拆分为搜索、鉴权、下载链接和文件获取四段，支持正常、部分异常、暂时不可用、待验证、未检测、未配置和停用；实际下载失败不会被普通连接检测覆盖成绿色。
- 扫描统计在处理每个视频后立即更新，扫描期间管理页每 2 秒刷新；完成后保留本次结果，容器重新启动时清零，不做历史累计。
- 同一字幕源发生全局故障后会熔断并直接使用其他来源；每个最终失败的视频仍保留独立任务，保证概览数字与任务筛选结果一致。

- 媒体字幕库默认按文件夹逐层浏览，不再一次列出所有内容；可切换到“全部媒体”分页总览。
- 服务设置提供容器端文件夹选择器，可从 `/media` 中多选实际要扫描的电影、电视剧和动漫目录。
- `/media` 只作为浏览入口，不能作为扫描根目录；全新安装没有隐式扫描目录，只扫描明确保存的具体目录。
- 最近一次扫描的视频、匹配、下载和失败数不再历史累加；重叠配置目录中的同一文件也只计一次。
- 电影按单片显示；电视剧和动漫按剧名折叠汇总，展开后按季集处理单集。
- 支持 `S01E03`、`E03`、`EP03`、`标题 - 03`、`第03集` 等常见集号，以及 `Season 01`、`S01`、`第1季` 目录。
- 显示每个视频已有的外挂字幕、格式、语言和中文字幕状态。
- 自动下载按目录策略控制：华语电影、电视剧和动漫默认仅手动，外语电影可参与定时自动下载。
- 不再根据文件名是否含汉字判断视频语言；中文文件名的外语片不会被误排除。
- 只读 NAS Tools/Kodi 风格 NFO，使用片名、原片名、简介、类型、评分、年份、季集和 IMDb/TMDB ID；读取本地 `poster.jpg`、`folder.jpg`、`fanart.jpg` 等图片，不重复连接 TMDB。
- 可配置额外的“仅手动目录”；仅手动项目仍统计为缺少字幕，并保留单片/单集下载按钮。
- 单片/单集一键按评分尝试候选并自动降级，也可以手动选择搜索结果并保存到视频旁边。
- SubHD、ASSRT、OpenSubtitles 等已启用来源并发搜索并统一评分。
- OpenSubtitles 502/503/504、429 和鉴权错误显示为简洁中文，不再把整段 HTML 错误页写入任务记录。
- ZIP、RAR、7z 解包，ASS/SSA/SRT/VTT/SUB 选择。
- UTF-8、UTF-16、GB18030、BIG5 等常见编码转 UTF-8。
- 定时扫描、已有中文字幕检测、自动下载和规范命名。
- SQLite 持久化、任务历史、下载历史和 Svelte 5 管理页。
- 管理页面各区域独立加载并带请求超时；单个接口异常不会锁死整个页面。
- 概览页提供醒目的“检测全部”按钮；OpenSubtitles 的搜索、登录鉴权和真实下载结果分别展示。
- linux/amd64、linux/arm64 多阶段 Docker 构建。

SubtitleHub 不提供网易爆米花或其他 ASSRT 客户端接入接口。服务设置中的 ASSRT Token 仅用于 SubtitleHub 访问上游射手网。

## 快速部署到 NAS

### 1. 构建镜像

必须把源码包解压到一个**全新的空目录**，不要覆盖旧源码目录。ZIP 覆盖解压不会删除旧文件，旧版已移除的文件（例如 `internal/server/assrt.go`）残留时会导致构建失败。

~~~bash
mkdir -p /path/to/subtitlehub
unzip SubtitleHub-v0.2.27-source.zip \
  -d /path/to/subtitlehub
cd /path/to/subtitlehub
~~~

正式 Dockerfile 使用 BuildKit cache mount，不支持 `DOCKER_BUILDKIT=0`。正常正式构建保留 layer/cache mount，完整 Dockerfile 仍会独立执行全部测试门禁：

~~~bash
version=$(sh scripts/release-version.sh)
docker buildx build \
  --builder subtitlehub-lts \
  --progress=plain \
  --network=host \
  --build-arg "APP_VERSION=$version" \
  --load \
  -t "wstxwd007/subtitlehub:$version-local" .
~~~

如果环境支持 `docker-container` builder 且 `subtitlehub-lts` 尚不存在，可以创建一次独立 builder；不要清理 NAS 上其他项目的全局缓存：

~~~bash
docker buildx create \
  --name subtitlehub-lts \
  --driver docker-container \
  --use

docker buildx inspect subtitlehub-lts --bootstrap
~~~

需要验证不复用镜像 layer 的 cold build 时，才在上述 `buildx build` 命令中增加 `--no-cache`，或执行 `make docker-cold`；BuildKit cache mount 仍由当前 builder 管理。需要连 cache mount 也隔离时应使用临时独立 builder，而不是清理其他项目的全局缓存。正常重复构建不要使用 `--no-cache`。

NAS 的 default BuildKit/ZFS 或 `docker-container` overlayfs 与 NAS 存储驱动不兼容时，可在同一源码 revision 已通过正式验证后使用候选镜像加速路径。NAS 宿主不需要安装 make，推荐直接执行：

~~~bash
time sh scripts/docker-fast.sh
~~~

有 make 的开发环境可以执行 `make docker-fast`；该 target 只向同一个 shell 脚本传递版本、镜像和 Builder 参数，不维护第二套构建逻辑。

脚本会打印前置门禁提示，使用 `wstxwd007/subtitlehub-builder:node24-go1.26-v1` 在容器内重新执行 `npm ci`、fresh Vite production build 和 Go 1.26 CGO production build；不会调用宿主 Node/npm/Go。最终二进制临时写入 `.build/subtitlehub`，随后 `Dockerfile.fast` 通过 `DOCKER_BUILDKIT=0` 仅组装 Alpine runtime、运行依赖、用户/组、入口、健康检查和当前二进制。成功或失败退出时都会清理 `.build`、`web/node_modules` 和 `web/.svelte-kit`，保留本次正式生成的 `internal/webui/dist`。

可用环境变量覆盖 APP_VERSION、IMAGE 和 BUILDER_IMAGE。完整提交绑定的候选版本可由 `sh scripts/release-version.sh candidate <完整提交 SHA>` 生成。默认版本来自源码，默认 Builder 为专用加速镜像。

该路径不会重复运行前端检查/测试、Go test 或 `go vet`，因此不能替代 `make verify` 或正式 Dockerfile 的独立门禁。它依赖可选的私人 Builder，仅用于 NAS/local 测试和候选镜像；正式发布仍以完整 BuildKit Dockerfile 为准。

### 2. 启动容器

先把宿主机路径和 PUID/PGID 换成你的 NAS 实际值：

~~~bash
docker run -d \
  --name subtitlehub \
  --restart unless-stopped \
  -p 19036:80 \
  -e TZ=Asia/Shanghai \
  -e PUID=1000 \
  -e PGID=1000 \
  -e UMASK=022 \
  -v /path/to/subtitlehub-data:/data \
  -v /path/to/media:/media \
  wstxwd007/subtitlehub:0.2.26
~~~

容器必须对媒体挂载目录拥有写权限，才能把字幕保存到视频旁边。打开 `http://NAS-IP:19036` 进入管理页。

也可以先修改 `docker-compose.yml` 中的媒体路径，再执行：

~~~bash
docker compose pull
docker compose up -d
~~~

## 从旧版本升级

v0.2.24 保留 v0.2.23 的配置数据库、任务历史与有效重型缓存；v5 媒体索引自动失效重建：

- 原有字幕源、具体媒体目录、仅手动策略、任务和下载记录保留。
- 扫描计数会在容器启动时清零；扫描期间实时更新，完成后保留最近一次结果。
- 如果旧配置只有过于宽泛的 `/media`，升级时会自动移除。请进入“服务设置 → 选择文件夹”，明确选择 `/media/links/电影`、`/media/links/电视剧`、`/media/links/动漫` 等具体目录。
- 不会读取或修改 NAS Tools 数据库；媒体详情和图片只从媒体旁已有的 NFO/JPG/PNG/WebP 文件读取。
- v0.2.24 使用状态版本 12、媒体索引版本 6、媒体身份版本 3；SQLite 与有效普通视频缓存复用，旧 v5 索引由程序自动重建，不要求手工删除数据。
- 如果不需要旧配置和记录，可在停容器后清空 SubtitleHub 的 `/data` 挂载目录，按全新服务初始化。
- 旧“目录导入”配置不再载入；已有 `/data/imports` 文件夹不会被程序删除，但不再参与搜索。请在媒体卡片直接上传需要的本地字幕。
- 未开启内嵌检测时只显示“缺外挂中文”；开启后执行“刷新变更”或“完整重建”，统计才会切换为可确认的“缺中文字幕”。

升级源码构建时同样必须解压到新的空目录，不要把 v0.2.24 覆盖到旧源码目录。

升级示例：

~~~bash
docker stop subtitlehub
docker rm subtitlehub

docker run -d \
  --name subtitlehub \
  --restart unless-stopped \
  -p 19036:80 \
  -e TZ=Asia/Shanghai \
  -e PUID=1000 \
  -e PGID=1000 \
  -e UMASK=022 \
  -v /path/to/subtitlehub-data:/data \
  -v /path/to/media:/media \
  wstxwd007/subtitlehub:0.2.24
~~~

## 首次配置

v0.2.25 R3 首次部署时，无须 SSH：在 Portainer 容器 Logs 中找到最新的 `SUBTITLEHUB_SETUP_CODE=`，打开网页初始化向导，输入等号后的 48 位激活码并设置至少 12 个字符的管理员密码。完成后正常登录。激活码 30 分钟有效，错误尝试 10 次后须在本地重启容器；已有管理员账户不受影响。日志须保密；使用 `SUBTITLEHUB_WEB_SETUP=false` 可禁用网页初始化，保留本地 CLI。参见 [管理员认证与恢复](docs/ADMIN_AUTH.md)。

1. 进入“服务设置”。
2. 按需要启用 `SubHD Web`、ASSRT、OpenSubtitles。配置卡默认折叠，点击“编辑”展开；SubHD 通常不需要 Cookie，只有浏览器已完成站点验证时才填写。
3. ASSRT 需要自己的上游 Token；OpenSubtitles 的 API Key 可搜索，自动下载还必须填写用户名和密码。
4. 在“字幕源管理与顺序”中分别设置搜索顺序和自动下载顺序。
5. 点击“选择文件夹”，从 `/media` 进入并勾选具体媒体目录，例如 `/media/links/电影`、`/media/links/电视剧` 和 `/media/links/动漫`；不要选择 `/media` 本身。
6. 如有其他不希望定时下载的分类，填写“额外仅手动目录”。
7. 保存配置并点击“检测连接”。
8. 进入“字幕搜索”，默认按文件夹逐层查看；媒体卡片可直接上传本地字幕，剧集卡片可批量上传。

## 目录与持久化

| 容器路径 | 用途 |
| --- | --- |
| `/data/subtitlehub.db` | 设置、任务、索引和统计 |
| `/data/cache/media-index.json` | 最近一次媒体索引快照；刷新失败时继续使用 |
| `/data/downloads` | 手动搜索未指定视频时的保存目录 |
| `/data/cache` | 临时下载与解压缓存 |
| `/media` | 媒体库浏览挂载点（不会自动作为扫描目录） |

升级容器时保留 `/data` 即可。

## 字幕命名

自动下载后，字幕与视频放在同一目录：

~~~text
The.Last.of.Us.S01E03.mkv
The.Last.of.Us.S01E03.zh-CN.ass
~~~

## 本地上传与增量刷新

- 可发现的视频扩展名为 `.mkv`、`.mp4`、`.avi`、`.mov`、`.m4v`、`.ts`、`.m2ts`、`.wmv`、`.flv`、`.webm`、`.iso`、`.rmvb`、`.rm`、`.mpg`、`.mpeg`，大小写不敏感。
- `.vob` 暂不作为普通视频文件发现。DVD 的 `VIDEO_TS` 往往包含多个菜单、主标题和分段 VOB；在实现可靠的主标题选择前，将每个 VOB 建成独立媒体会造成严重误计数。
- 电影或单集：点击对应卡片的“上传本地字幕”，选择一个字幕或压缩包。
- 电视剧或动漫：点击剧集卡片的“批量上传字幕”，可多选字幕或上传 ZIP。字幕名应保留集数，例如 `Show.S01E03.zh.srt`、`Show.E03.ass` 或 `第03集.srt`。
- 后端只允许把文件写到已配置媒体目录内，单文件上限 32 MiB、单次请求上限 128 MiB。ZIP 解压有文件数和总大小限制；RAR/7z 适合单片上传，剧集批量建议 ZIP 或直接多选字幕文件。
- “刷新变更”会遍历目录项以发现增删改，但 NFO、海报、字幕正文和 ffprobe 只对签名变化的视频重新读取；“完整重建”才会丢弃缓存并重读全部元数据。
- 定时扫描不会按小时重新请求整库字幕。失败后分别等待 6、12、24 小时，视频或旁边的 NFO/字幕发生变化、Provider 配置变化时会立即失效旧等待记录。

程序识别 `.zh`、`.chs`、`.cht`、简体/繁体等文件名标记，也会抽样检查文本字幕正文中的中文。正文检测支持 UTF-8、UTF-16，以及容器内 `uchardet`/`iconv` 可识别的 GB18030、BIG5 等常见编码；管理页会显示“文件名标记”或“字幕内容（编码）”作为判断依据。

“已有外挂中文字幕”只表示视频旁找到了关联字幕文件；“内嵌中文”表示 `ffprobe` 检测到 MKV/MP4 中可选择的中文字幕轨。检测开启且可用时，“有中文字幕”是两者并集，“缺中文字幕”要求两者都不存在。检测关闭或异常时，页面只显示“缺外挂中文”并标记内嵌状态未知。画面中烧录、字幕菜单无法选择的硬字幕不会自动做 OCR，请在媒体卡片使用“忽略”：电影只忽略该片，电视剧和动漫会按整部剧忽略。忽略项不进入统计和自动扫描，可随时恢复。

如 NAS Tools 已在视频旁生成同名 `.nfo`、`movie.nfo`、单集 `.nfo` 或剧目目录中的 `tvshow.nfo`，SubtitleHub 会只读这些本地元数据。它还会识别常见的 `poster.jpg`、`folder.jpg`、`cover.jpg`、`fanart.jpg` 和对应视频名前缀图片。目录策略优先于 NFO，NFO 只用于展示和提高字幕搜索匹配度。

## 外挂字幕管理

- “字幕管理”列出当前媒体索引中与视频关联的外挂字幕；内嵌字幕不属于文件，不能在这里删除。
- “低评分”只包含评分已知且低于当前阈值的字幕。新下载会保存匹配分；旧任务能够关联时会推断历史分数，其余显示“评分未知”并且绝不自动勾选。
- 删除是永久文件操作，执行前必须在浏览器确认。服务端会再次验证媒体根目录、视频关联、同目录同名关系、普通文件及符号链接状态，不能通过请求删除任意路径。
- `.idx`/`.sub` 会作为一组处理。删除后下载历史保留并标记为已删除，影片会进入增量刷新和重新匹配范围。

## Docker Hub 多架构发布

正式发布流程、GitHub Actions Secrets 配置、版本标签和拉取命令见 [Docker Hub 发布说明](docs/DOCKER_HUB.md)。

镜像目标为 `wstxwd007/subtitlehub`，支持 `linux/amd64` 与 `linux/arm64`。版本标签推送后由 GitHub Actions 自动构建并发布；只有正式版本标签会更新 `latest`。
## 开发

正式验证使用 Go 1.26、Node.js 24、SQLite 开发库和 C 编译器。

~~~bash
make web
make test
make verify
make build
make docker
# 仅用于显式 cold validation：make docker-cold
# 同一 revision 通过 make verify 后：sh scripts/docker-fast.sh
# 有 make 的开发环境也可使用：make docker-fast
make source-package
SUBTITLEHUB_DATA_DIR=./data SUBTITLEHUB_LISTEN=:19036 ./subtitlehub
~~~

前端开发服务器：

~~~bash
cd web
npm install
npm run dev
~~~

Vite 会把 `/api` 和 `/healthz` 代理到本机 19036 端口。

## API

完整规范见 [docs/API.md](docs/API.md)、[docs/openapi.yaml](docs/openapi.yaml) 和 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/healthz` | 容器健康检查 |
| GET | `/api/admin/media` | 读取媒体目录与字幕状态 |
| POST/GET | `/api/admin/media/refresh` | 后台刷新媒体索引 / 查询刷新进度 |
| GET | `/api/admin/directories` | 浏览允许选择的容器媒体目录 |
| GET | `/api/admin/media/image` | 读取配置媒体目录内的本地海报 |
| POST | `/api/admin/media/download` | 为指定视频自动匹配并保存字幕 |
| POST | `/api/admin/media/save` | 保存手动选择的字幕 |
| POST | `/api/admin/media/upload` | 浏览器直接上传单片或整部剧字幕 |
| POST | `/api/admin/media/ignore` | 忽略/恢复单部电影或整部剧 |
| GET | `/api/admin/subtitles` | 获取外挂字幕清单、来源和匹配分 |
| POST | `/api/admin/subtitles/delete` | 删除经当前媒体索引确认的外挂字幕 |
| POST | `/api/admin/search` | 手动聚合搜索 |
| POST | `/api/admin/scan` | 启动媒体扫描 |

## 安全说明

- v0.2.24 的管理页面面向可信家庭局域网，管理 API 默认不设登录页。
- 不要把 19036 端口直接暴露到公网。如需远程访问，请放在带身份验证和 HTTPS 的反向代理后。
- 上游凭据只保存在本地 SQLite 数据库中。
- 上游响应、下载文件和归档解包内容均有大小限制。
- 所有媒体写入目标都会验证真实路径位于已配置媒体根目录内。
- 文件夹选择器最多浏览 `/media` 和已配置媒体根目录；海报接口只能读取已配置媒体目录内、大小受限的本地图片。

请只下载和使用你有权获取的字幕，并遵守字幕站点条款及当地法律。

## License

MIT
