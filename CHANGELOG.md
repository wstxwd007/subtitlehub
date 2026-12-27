# Changelog

## 0.2.28

- 新增「保持登录 30 天（重启容器不失效）」选项：勾选后将 SHA-256 会话摘要、过期时间与 CSRF Token 原子持久化至 `admin-auth.json.sessions`（`0600` 权限，不落明文 Token）；退出登录、修改密码或 CLI 重置密码时立即撤销全部持久化会话；未勾选时保持原有 12 小时内存会话。
- 优化登录页与修改密码表单的密码管理器自动填充语义，并新增站点 `favicon.svg` / `favicon.ico` 消除 `/favicon.ico` 404。
- 补齐下载历史多页分页前后端测试与 `TasksPage` 翻页防御性焦点/边界校验，消除 E2E 视口切换宽度过渡竞态。
- 正式发布流水线 `docker-publish.yml` 切换为 Native 双架构（`ubuntu-24.04` amd64 + `ubuntu-24.04-arm` arm64，无 QEMU）构建、Trivy 扫描、真机烟测与无重建 OCI Index 组装推送；升级 Go 构建镜像至 `golang:1.26.12-alpine` 修复 4 项标准库高危 CVE。
- 增强 `github-release.yml`：创建正式 GitHub Release 时自动附带源码归档、`release-metadata.json` 与 `SHA256SUMS`。

## 0.2.24

- 收口失败任务证据快照：Grade、Release Fit、Identity Fit 和等级依据覆盖扫描、一键下载、fallback、时间轴拒绝及手动保存失败；不从历史 Score 构造 Grade。
- 证据视觉区分强身份/版本冲突、琥珀色弱片源差异和中性年份诊断；身份达标与自动下载资格分别统计。
- 新增有边界的标准库 MPLS 解析、主影片判定和歧义版本选择；BDMV 合并为稳定的一部逻辑电影，不将 STREAM 片段独立扫描。
- 字幕搜索、保存、上传、管理、删除与忽略共用原盘逻辑解析；字幕保存到电影目录，根为 BDMV 时限制在根内。
- 多片段/无法证明完整覆盖的 BDMV 禁用 MovieHash；片长来自播放列表，代表片段尺寸定向补 probe，内封中文按所有片段保守判断。
- StateVersion=12；mediaIndexVersion=6、mediaIdentityVersion=3；v5 索引自动重建，普通视频有效 ffprobe/MovieHash 缓存保持兼容。不升级依赖。


## 0.2.23

- 将候选拆分为身份证据 Grade（S/A/B/C/Reject）、片源适配级别和字幕偏好/质量；legacy score 仅保留兼容，不参与主排序或自动下载资格。
- 最终顺序为 Grade → 同等级 MovieHash → Release Level → Quality → Rating → DownloadCount → Provider priority → 稳定原始顺序；移除 ASSRT 固定“中文站点 +5”。
- 新增 minimum_match_grade（默认 A）；旧配置按 minimum_score 兼容映射，保存后维持 S90/A70/B50/C1 旧字段，不由分数生成候选 Grade。
- 电影 exact ID 不被年份差异直接排除；剧集年份差异仅作诊断，季/集与同层 ID 冲突保持硬排除。跨身份层级保持 unknown。
- 自动扫描、一键下载与 fallback 共用统一资格 helper；明确 Edition/Source family 冲突不自动选择，mixed 可 fallback，Provider 隔离、最多三次尝试和时间轴粗校验保持不变。
- 搜索 UI 以等级和片源状态为主视觉；详情消费结构化证据，手动保存按身份/等级/版本差异确认。新历史保存证据快照，旧历史显示“历史评分”，不反推等级。
- StateVersion=12、mediaIndexVersion=5、mediaIdentityVersion=2；无需删除 /data 或主动重建媒体索引，不升级依赖。

## 0.2.22

- Desktop Workspace 移除全局 1500px 居中限宽，Overview、Search、Tasks 与 Settings 外层面板使用 Sidebar 之外的完整可用宽度；内部表单和对话框继续保留合理可读宽度。
- Desktop Sidebar 增加 248px/72px 展开折叠、键盘可访问 Toggle、折叠导航提示和安全 localStorage 偏好；761~1100px 窄桌面自动 compact，放宽后恢复用户偏好。
- Overview 蓝紫色大 Hero 收口为紧凑运行状态条，保留服务状态、运行时长与上次扫描，不复制 KPI 或立即扫描操作，并明显提升首屏信息密度。
- Mobile 继续隐藏 Desktop Sidebar 并保留四项 Bottom Navigation；紧凑状态条、safe-area 间距、10px 导航标签与主要交互在 360/390/430px 下保持可读且无横向溢出。
- 新增 Workspace、Sidebar preference、Narrow Desktop、Hero density、Mobile safe-area 与 accessibility 回归测试；Provider、matcher、MinimumScore、MovieHash、媒体扫描及依赖均不变。
- SQLite 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需迁移。

## 0.2.21

- 将 TLS 证书过期、尚未生效和无法验证，以及 DNS、超时、连接拒绝/重置等 Provider-wide transport failure 接入现有 circuit；TLS 默认冷却 10 分钟，短网络故障默认 90 秒，HTTP 429 继续优先遵守 `Retry-After`。
- 手动 Provider 检测始终真实访问上游：失败会打开或刷新 circuit，成功会立即清除 circuit 并输出一次 `PROVIDER_RECOVERED`；普通搜索/下载在冷却期内跳过已知故障 Provider，其他 Provider 不受影响。
- Provider 状态增加进程内的最近成功/失败、连续故障起点、自动重试时间和连续失败次数；前端在故障时轻量显示持续时间与预计重试，不增加持久化字段或健康轮询。
- Cooldown 到期只允许下一次真实请求并清除过期的 `retry_at`，不会重置 `failure_since` 或连续失败次数；只有真实成功才结束连续故障周期。
- 新增 `PROVIDER_FAILURE`、`PROVIDER_CIRCUIT_OPEN` 和 `PROVIDER_RECOVERED` 结构化生命周期日志；matcher、评分、MinimumScore、Provider 顺序/fallback、MovieHash、ffprobe 与扫描链路均不变。
- SQLite 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需迁移。

## 0.2.20

- Provider 通用传输层错误增加 typed-first 诊断，友好区分 TLS 证书过期、尚未生效、无法验证，以及 DNS、连接拒绝/重置和超时；底层 cause 继续保留供日志排障，正式 TLS 校验不变。
- ASSRT、OpenSubtitles 与 SubHD 复用小型网络错误分类 helper，同时保留各自 HTTP、鉴权、限频、协议异常、mirror fallback 与 Provider 隔离语义。
- 单独检测字幕源时优先展示具体 `search_message`；搜索正常但真实下载待验证时不误报失败，概览长错误在桌面与移动端均可换行且不覆盖状态标签。
- 低置信摘要区分全部、部分和零 strong conflict，仅轻度强调“疑似错片”；折叠按钮保留更柔和的 `focus-visible`，普通低分候选的中性视觉与全局 rank 不变。
- matcher、评分权重、MinimumScore、Provider 顺序/fallback、MovieHash、ffprobe、SQLite 和媒体索引均不变；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.19

- 手动搜索响应增加服务端本次实际 `minimum_score`；前端按该阈值分为达标与低置信结果，保持后端顺序和全局 rank，低置信区默认折叠且可完整展开。
- `identity_fit` 增加由 matcher 既有 `strongConflict()` 同源生成的 `strong_conflict`；结果状态区分“匹配”“低置信”“疑似错片”，不在前端复制身份冲突规则。
- 搜索顶部增加结果、达标、低置信、最低分及异常字幕源摘要；全部结果低分时仍保持有结果状态，不误显示为空。
- 低分或明确身份冲突候选手动保存前增加确认，正常达标候选保持直接保存；自动下载、MinimumScore、Provider 排序/fallback 和评分权重不变。
- 身份、检索方法和片源 evidence 增加结构化视觉层级，并优化桌面与移动端折叠区；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.18

- 标题相似度计算忽略有限的英文功能词：`the`、`a`、`an`、`and`、`or`、`of`、`to`、`in`、`on`、`for`、`with`、`from`、`by`、`at`；这些词不再单独产生标题相似证据或分数。
- 完全一致的标题、包含实质词的英文部分匹配、中文标题及 `It`、`Up` 等短标题继续按原身份链路判定；全为功能词的标题仅在规范化 token 完全一致时匹配。
- `identity_fit.title` 与“片名相似”评分原因继续共用同一判定；评分权重、MinimumScore、Provider 排序/fallback、MovieHash、Release Fit、Edition 和时间轴逻辑均未改变。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需 SQLite 迁移或重建媒体索引。

## 0.2.17

- 明确 `match_method` 仅代表 Provider 检索路径；前端改为 MovieHash 命中、IMDb 检索、TMDB 检索和标题检索，不再把 title query 表述为“标题匹配”。
- 新增运行时 `identity_fit`，结构化输出标题相似、同层 IMDb/TMDB、年份、季数和集数的 exact/conflict/unknown 判断；分数、原因和证据共用同一身份判定。
- 零标题 token 交集显示“片名无直接相似证据”，缺失或无法比较保持 unknown；不据此过滤手动搜索结果或调整分值。
- 自动下载选择日志增加 title/imdb/tmdb fit；MinimumScore、Provider 排序/fallback、MovieHash、Release Fit、Edition 与时间轴校验均保持不变。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需 SQLite 迁移或重建媒体索引。

## 0.2.16

- 在运行时 `MediaInfo` 中保守解析 Extended、Director's Cut、Theatrical、Unrated、Uncut、Final Cut、Ultimate Cut 和 Special Edition；仅接受年份后的发行区且要求同区存在分辨率、片源或编码证据，避免片名与技术标签误判。
- Edition 一致加 4 分、明确冲突减 10 分、任一侧缺失保持中性；强身份冲突禁止正向补偿，负向 Edition 冲突仍保留，MovieHash 与统一排序层级不变。
- 搜索结果的 `release_fit` 增加向后兼容的 `edition` 证据，前端显示“版本一致”或“剪辑版本不同”，未知或旧响应缺失字段时不显示。
- 自动下载选择日志增加 `edition_fit`；时间轴校验、MinimumScore、Provider fallback、MovieHash、ffprobe cache 与依赖均不变。
- 状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变，无需 SQLite 迁移或重建媒体索引。

## 0.2.15

- 新增 SRT、ASS、SSA、VTT 文本字幕时间轴粗校验，直接使用 v0.2.14 已缓存的 `DurationSeconds`，不会为候选字幕再次运行 ffprobe。
- 自动候选在 Processor 完成解压、编码归一和文本校验后、原子写入媒体目录前检查最后一条有效 cue；只有超过 `视频时长 + max(60 秒, 5%)` 的明确异常才拒绝。
- 时间轴 reject 作为单个候选失败，继续按现有质量顺序尝试同 Provider 或其他 Provider 的合格候选；`minimum_score` 和每 Provider 最多三次尝试保持不变。
- Duration 缺失、格式不支持、无法可靠解析、字幕结束较早均保持 neutral；时间轴不进入 matcher score，手动点选和本地上传行为不变。
- 新增 `SUBTITLE_TIMELINE_CHECK` 及 `reason=timeline_reject` fallback 日志，并补齐 parser、保守阈值、写入前拒绝、连续 fallback、Provider 隔离和 MinimumScore 联合测试。
- SQLite、媒体索引、Provider API、MovieHash、ffprobe cache 与依赖均不变；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.14

- 合并视频 Duration 与内嵌字幕轨的 ffprobe 生命周期；一次探测同时返回两类元数据，并按真实路径、大小、mtime 和 probe 版本持久缓存。未变化视频复用，视频变化精确失效，探测失败不阻塞媒体扫描。
- 视频二进制变化在增量扫描时主动失效 ffprobe 与 MovieHash cache；NFO、外挂字幕或封面变化仍更新 MediaItem，但不重算上述重型缓存。Duration 仅作为 API/索引基础字段，不参与 matcher 或字幕评分。
- 重叠 MediaRoots 归一为最小有效扫描集合，避免重复目录遍历、重复视频和昂贵操作；删除仍被父根覆盖的冗余子根时媒体和签名继续复用。
- media-index 保持 v5 和现有原子写入，同时严格校验 JSON、版本、核心集合、条目路径和签名一致性；损坏缓存统一记录 `MEDIA_INDEX_INVALID action=rebuild` 并安全全量重建。
- `MEDIA_SCAN_RESULT` 增加 `duration_ms`，新增汇总型 `MEDIA_SCAN_PERF`，记录 roots、files_seen、videos、ffprobe run/reuse/invalidation 与 MovieHash invalidation；补齐缓存、sidecar、重叠 root、NAS 目录、扩展名和 API 数组契约测试。
- SQLite、Provider、matcher 和依赖均不变；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.13

- 修复 Provider priority 二次稳定排序覆盖匹配分的问题；手动搜索与自动下载统一按强身份有效性、MovieHash、Score、Release Fit、Rating、DownloadCount 排序，SearchOrder / DownloadOrder 仅作为完全同质候选的最终 tie-break。
- `minimum_score` 继续只负责自动下载资格过滤并保持候选顺序；MovieHash 不改变分数、不绕过门槛，下载失败继续尝试下一高质量合格候选。
- 搜索结果新增结构化 `release_fit`，稳定区分 Source exact/family/conflict/unknown、Resolution exact/conflict/unknown 和 Release Group exact/different/unknown；现有评分数值不变。
- 前端结果卡新增 MovieHash/IMDb/TMDB/标题和片源适配证据 chips，未知状态不显示，详细中文评分依据继续保留；自动下载选择与 fallback 增加结构化日志。
- 不修改 Provider 配置或数据格式；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.12

- NFO 身份在运行时分为 movie、series 与 episode 层；剧集同时保留系列和单集 IMDb/TMDB ID，matcher 只比较同层 ID，未知层级保持中性，避免系列 ID 与单集 ID 互相触发强冲突扣分。
- OpenSubtitles 搜索结果保留实际 `moviehash` / `imdb` / `tmdb` / `title` 命中方式；剧集 ID fallback 按单集后系列执行，各查询条件继续隔离且非空短路。
- MovieHash 精确命中成为不改变分数的独立排序证据；最终跨 Provider 合并时先保护强身份有效性与 MovieHash exact，再在同一证据等级内应用 Provider `search_order` / `download_order`，因此 `minimum_score`、Provider fallback 与既有 Source/Resolution/Release Group 分值语义不变。
- 身份层级与命中方式不持久化；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.11

- OpenSubtitles 在 MovieHash 可用时优先执行独立 hash 查询；命中后保持非空短路，空结果继续回退 IMDb、TMDB 和标题查询，没有 MovieHash 时保持原顺序。
- matcher 在统一 `MediaInfo` / `releaseFit` 链路中保守解析 Scene/P2P 尾部与动漫方括号前缀 Release Group，并过滤技术标签和 CRC，避免把 `Spider-Man` 等普通标题误判为发布组。
- 发布组一致加 4 分、明确不同减 2 分、任一侧缺失保持中性；强 IMDb/TMDB/年份/季集冲突禁止正向加分，负向差异仍保留，100 分候选沿用同一适配度进行同分排序。
- Release Group 只从真实视频路径和 Provider 已有结果文本运行时提取，不持久化、不新增网络请求；Source/Resolution、MinimumScore、DownloadOrder、Provider fallback 及数据版本保持不变。

## 0.2.10

- 为 ZIP/RAR/7z 字幕归档增加条目数、候选数、解压总量、临时磁盘、外部命令输出和超时上限；ZIP 改为单遍择优，避免全部候选正文同时驻留内存。
- 扫描上下文内合并高频状态持久化，正常完成、提前失败和取消都会统一刷新；手动配置和独立操作仍即时写入 SQLite。
- 修复 `CachedMediaLibrary` 在读锁释放后才深拷贝切片造成的并发竞态。
- 配置中仍存在但暂时不可用的媒体根保留上一次可信条目、签名及关联缓存；明确移除配置根时继续正常清理。
- `/data/downloads` 根据最近 500 条下载历史回收不再引用的普通文件；清理只在启动与保存后执行且不越出应用管理目录。
- 前端剧集和直接子目录分组改为原位追加，消除大媒体库重复扩展数组的 O(N²) 开销。
- 不修改 Provider、评分、扫描业务语义、依赖或 Docker 构建架构；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.9

- 收窄 Docker `APP_VERSION` cache invalidation：版本号只影响 Vite production build、Go ldflags 和 OCI label，不再使 npm、编译工具链或 runtime 依赖安装层失效。
- 官方 Dockerfile 使用 BuildKit npm 下载缓存和 Go build cache；仍独立执行前端 check/test/build 与 Go test/vet/build，不依赖私人 Builder，也不复用宿主 `node_modules` 或旧二进制。
- Docker context 排除源码包已有的 `internal/webui/dist`，镜像内 embedded frontend 只来自本次 web-builder；source package 继续包含正式 production bundle。
- Makefile 保留缓存构建 `docker` 与显式无缓存验证 `docker-cold`；新增可选 `docker-fast`，在同一 revision 已通过 `make verify` 后使用固定 Builder 重建 fresh production bundle/CGO 二进制，再由 classic builder 仅组装 NAS 候选 runtime image。
- 新增极小的 `Dockerfile.fast`，不包含 npm、测试、vet 或源码编译；正式 BuildKit Dockerfile 和发布门禁保持不变且不依赖私人 Builder。
- 新增不依赖 make 的 `scripts/docker-fast.sh` NAS 入口；Makefile `docker-fast` 改为转发到该脚本。成功和失败路径统一清理项目内 `.build`、`web/node_modules` 与 `web/.svelte-kit`，保留本次 production bundle。
- 不修改业务、依赖或数据格式；状态版本 12、媒体索引版本 5、媒体身份版本 2 保持不变。

## 0.2.8

- Source 从粗粒度 family 拆分为 `webdl`、`webrip`、`bluray`、`bdrip`、`remux`、`hdtv`、`dvdrip`；常见连字符、空格和大小写写法统一解析。
- 评分改为精确 Source `+5`、同 family 不同 Source `+2`、明确 family 冲突 `-8`；复合 REMUX 保留底层 BluRay/Web family，避免不同来源 REMUX 被误判为精确一致。分辨率和强身份冲突规则保持不变。
- 媒体索引升级到 v5、媒体身份版本升级到 2，v4 索引自动失效重建；SQLite 状态版本保持 12，用户配置、任务、下载历史和字幕文件不受影响。
- 媒体索引刷新后同步清理已不存在视频的 MovieHash 缓存，保留仍在索引中的有效条目。
- Provider Manager 增加幂等关闭并释放空闲 HTTP 连接；配置替换关闭旧 Manager，App 关闭会取消内部运行上下文、等待后台任务并安全处理重复关闭。
- 删除未使用的缓存子目录与清理 ticker、旧 `ProviderSettings.Order` fallback、早期状态迁移和旧 OpenSubtitles 任务文案清洗；当前任务在写入时直接规范化 `occurrences` / `targets`。
- 保持状态版本 12、MovieHash 算法与 fallback、公共数组非空契约，以及 `minimum_score` / Provider `download_order` 语义不变。

## 0.2.7

- 将现有文件名 parser 的 Source family 与 Resolution 正式接入统一 matcher：真实视频片源从 `SearchRequest.VideoPath` 解析，SubHD / ASSRT / OpenSubtitles 候选继续从现有 release、file name 和 title 文本解析，不增加 ffprobe 或视频读取。
- Source 同 family +5、明确冲突 -8；Resolution 相同 +3、明确冲突 -4；缺失元数据保持中性，4K 仅在比较时归一化为 2160p。
- IMDb、TMDB、Year、Season 或 Episode 明确冲突时禁止片源特征正向补偿；100 分封顶的同分候选继续以片源适配度排序，再使用 Rating / DownloadCount。
- 新增 `ParseRelease`，避免裸 release 尾部 `.WEB-DL`、`.2025` 等被 `filepath.Ext` 当作真实文件扩展名剥离；普通视频文件解析语义保持不变。
- 增加 Source / Resolution 匹配、冲突、缺失、常见写法、身份冲突、100 分同分排序、Manager 集成及首次/增量媒体索引回归测试。
- 保持 MovieHash 缓存与 fallback、状态版本 12、媒体索引 v4、`minimum_score` 自动下载资格和 Provider `download_order` 语义不变。

## 0.2.6

- 将 OpenSubtitles 标准 MovieHash 正式接入扫描自动下载、媒体库一键下载和具体媒体手动搜索；所有媒体入口均由后端根据已验证的真实视频路径生成 hash。
- 在现有 SQLite 状态中增加 MovieHash 持久缓存，按真实路径、文件大小和纳秒级 mtime 复用或失效；服务重启后仍可命中。
- 文件过小、不可读或 hash 计算失败时继续现有 IMDb、TMDB 和标题 fallback，不影响 ASSRT/SubHD，也不改变 Provider 失败隔离。
- 增加标准算法向量、异常文件、缓存复用、大小/mtime 失效、重启持久化、搜索降级和媒体请求上下文回归测试。
- 保持 v0.2.5 的 `minimum_score` 自动下载资格和 Provider 下载顺序语义，不引入 Source、Resolution、FPS 或完整片源适配评分。

## 0.2.5

- 修复扫描自动下载和媒体库“一键下载字幕”在按 Provider 下载顺序排序后只检查首个候选分数的问题：现在会先判断是否存在达到 `minimum_score` 的候选，再排除低分候选，并在合格候选中保持既有下载顺序继续跨 Provider fallback。
- Provider 下载失败不会再降低自动下载最低分；所有候选低于阈值时不会发起下载。
- 新增低分优先 Provider 不阻塞高分后备 Provider、合格候选顺序、合格 Provider 下载失败 fallback 与全低分拒绝下载回归测试。

## 0.2.4

- 将任务记录与下载记录的移动端展示改为纵向卡片；隐藏主视图中的长媒体路径，并提供详情展开。桌面端继续使用紧凑表格，移动端状态筛选与底部安全间距同步整理。
- 统一 `scan`、`download`、`media-download`、`upload` 四类任务的中文标签；批量上传部分成功时新增 `partial` 状态及独立筛选。
- 为新扫描和上传任务增加可选结构化 `summary`，扫描任务同时保存 `targets`。旧任务仍通过 `message` 兼容展示，无需迁移数据库。
- 媒体发现增加不区分大小写的 `.rmvb`、`.rm`、`.mpg`、`.mpeg`；新增 RMVB 外挂字幕关联、上传、忽略、增量复用与重启恢复端到端测试。`.vob` 继续排除，避免把 DVD 分段误识别成多部影片。
- 审计管理 API 必需集合，后端保证空集合编码为 `[]`，前端在 API 边界集中归一化旧 `null`；搜索评分依据、媒体内嵌轨/类型、Provider 顺序与镜像地址等集合均纳入契约。
- 新增组件级渲染边界和脱敏 `WEB_UI_RENDER_ERROR` 日志。单个媒体、任务或下载卡数据异常时只替换该卡，不中断整页；原有 `MEDIA_BROWSER_*` 诊断保持不变。
- 新增 `make verify` 发布门禁，Docker 构建也执行前端检查/测试/构建、Go 测试与 `go vet`；源码打包脚本输出文件名、字节数和 SHA-256。
- 保留媒体索引 v4、真实视频 `path` 操作锚点及 v0.2.3 的 `subtitles: []` 修复；未重写媒体浏览核心，也未新增独立字幕管理导航。

## 0.2.3

- 根据 `MEDIA_BROWSER_NAV/API/STATE/RENDER` 关联日志定位到最终根因：无字幕影片在增量索引复用时，空 `Subtitles` slice 被克隆为 nil，API 输出 `subtitles: null`，Svelte 模板读取 `.length/.map()` 后中断该操作卡渲染；有字幕影片因数组非空而不受影响。
- 修正媒体 JSON 契约：索引加载、增量克隆、缓存读取和持久化保存均保证必需的 `subtitles` 字段始终为数组；空集合固定输出 `[]`。
- 前端在媒体 API 边界归一化 `subtitles`、`embedded_subtitles` 和 `genres`，即使接入旧索引或异常响应中的 `null` 也不会中断整棵 Svelte 渲染树。
- 新增“首次扫描与第二次增量复用均输出 `subtitles: []`”的 Go 回归测试、媒体 API 原始 JSON 契约测试，以及前端旧空值自愈测试。
- 保留媒体索引 v4；该修复兼容并自动规范化现有 v4 缓存，无需删除数据库或强制完整重建。

## 0.2.2

- 重写媒体浏览实体模型：真实视频 `path` 是唯一操作锚点；目录仅用于导航，`directory_path` 降级为展示/诊断字段，不能再把已经命中的影片或剧集操作卡过滤掉。
- 从实际视频路径计算电影/剧集 `anchorPath`，统一折叠 `BDMV/STREAM`、`VIDEO_TS` 和常见 Season 目录；电影操作主键固定为视频路径，电视剧/动漫按剧聚合但每集操作仍携带真实视频路径。
- 媒体索引升级到 v4，旧索引自动废弃重建；媒体身份算法版本进入设置指纹，防止未来同一索引格式下继续复用结构过时的目录、类型和剧集字段。
- 新增媒体浏览关联诊断：目录点击自动记录 `MEDIA_BROWSER_NAV/API/STATE/RENDER`，只有命中视频却缺少操作实体或 DOM 行时才展开 `MEDIA_BROWSER_INCONSISTENCY` 与候选视频详情。
- 增加叶子范围硬性一致性检查：筛选命中的每个真实视频路径必须出现在最终电影或单集操作行中，禁止静默显示空白。
- 字幕管理移入电影、单集和整剧卡片，并增加当前目录批量入口；删除独立主导航菜单，同时保留低分筛选、安全单项/批量删除及下载历史审计。
- 新增旧错误 `directory_path`、BDMV 实际路径、深层 Season 剧集聚合、媒体索引 v3 拒绝加载、诊断链路和四项移动导航回归测试。

## 0.2.1

- 媒体发现改为以实际视频文件为唯一事实来源。后端为普通视频、`BDMV/STREAM` 和 `VIDEO_TS` 统一生成逻辑媒体目录；前端删除 `entityKey` 及实体叶子兼容分支，只按后端 `directory_path` 构造目录、统计、筛选和操作卡。
- 媒体索引升级到 v3，旧快照自动失效并后台重建；增加真实 BDMV/VIDEO_TS 文件系统测试，以及“筛选命中后进入单片目录仍显示操作卡”的前端回归测试。
- 新增独立“字幕管理”页面和 `GET /api/admin/subtitles`，显示外挂字幕的关联视频、来源、语言、格式、大小、检测依据、匹配分及可删除状态。
- 新增 `POST /api/admin/subtitles/delete`，支持单个或批量删除当前索引中与视频精确关联的外挂字幕；限制为已配置根目录内的同目录同名普通文件，拒绝符号链接和任意路径，IDX/SUB 配对处理。
- 文件引用和下载记录保存匹配分与目标视频路径；可由旧成功任务推断的评分会用于历史字幕，其余明确标记为未知且不会被低评分批量选中。
- 字幕删除后保留下载历史并写入删除时间，实时修补媒体索引、清除对应扫描退避并启动增量刷新。
- 状态版本升级到 11；增加字幕清单、删除安全边界、API、筛选和移动端五项导航测试。

## 0.2.0

- 重建媒体浏览架构，将目录节点与电影/整剧实体分离；单影片和整剧通过稳定 `media_id` 打开，不再依赖路径叶子猜测。
- 媒体索引升级到 v2，并为每个视频和逻辑媒体实体生成稳定 ID；旧索引自动作废后后台重建。
- 目录范围、七项统计、筛选命中、分页和操作卡合并成一次性页面模型，移除会出现局部旧数字和空卡片的多级响应式派生。
- 结果区域按导航事务整体更新，修复录屏中的“当前目录总数 1，但筛选仍显示全库 108 且影片操作卡为空”。
- 电视剧/动漫使用原生 `details/summary` 展开具体剧集，移除失效的 `expandedSeries` 状态映射。
- 增加 108 部外语电影到单部 BDMV 影片的端到端模型回归、稳定实体选择、原子统计/操作卡一致性和整剧展开结构测试。

## 0.1.19

- 修复 v0.1.18 中媒体目录显示“当前条件命中 1 个视频”但影片操作卡仍为空的回归；保留 v0.1.18 的概览、任务和下载空数组修复。
- 删除 `filteredItems` 与 `buildMediaUnits()` 各自执行一次状态匹配的双重筛选链：当前 scope 只筛选一次，再把同一批项目投影到电影/整剧显示单元。
- 电影、剧集、目录统计、筛选按钮和最终操作卡共享同一个项目集合；整剧仍保留全部集数，同时只展开当前筛选命中的集。
- 将最终目录分组提取为纯函数，新增普通 MKV、BDMV 深层路径、缺中文字幕、整剧部分命中和最终分组完整链路回归测试。
- 当前文件夹的七个状态筛选数字继续统一使用当前 scope，不再混用全库数字；状态 schema 保持 10，不修改现有 `/data`。

## 0.1.18

- 修复全新或暂无历史记录的数据库把 `recent_tasks`、任务和下载集合编码为 `null` 的问题；管理 API 现在稳定返回 JSON 数组 `[]`。
- 前端在 API 边界统一归一化概览、任务和下载响应，即使连接到旧后端返回的 `null` 也不会因读取 `.length` 中断渲染。
- 根治运行概览长期骨架屏、侧栏一直显示“正在连接”，以及任务页下载记录长期“刷新中”的同源空集合异常。
- 明确区分“刷新媒体目录”与“字幕扫描”：前者只更新媒体索引，不伪造任务/下载历史；空状态提示用户点击“立即扫描”后才会产生扫描任务。
- 增加空数据库 API 契约、前端空值归一化，以及任务/下载历史跨重启持久化回归测试；状态 schema 保持 10，不清空现有 `/data`。

## 0.1.17

- 按最新录屏的完整组合场景重构媒体目录状态：目录统计、筛选命中、子目录导航与最终影片/整剧操作卡均由 `buildMediaBrowserState()` 从同一原始 scope 一次派生。
- 修复外语电影、仅手动、缺中文字幕且实际视频位于 `BDMV/STREAM` 等深层路径时，进入逻辑影片目录后只剩面包屑和空白区域的问题；不再为单片、BDMV 和 missing filter 分别堆叠兜底。
- 修复移动端 `.media-item-actions` 被后置 `grid-column: auto` 塞入 64 px 海报列的问题；360～430 px 下统一为跨整卡的 2×2 操作网格。
- 服务响应、健康检查与概览增加嵌入式 Web bundle 指纹；页面同时比较服务版本、前端版本和实际 JS 文件名，手机与桌面均可见不一致警告并可强制重新载入入口页。
- Docker 镜像增加 OCI 版本标签，NAS 构建说明默认使用新源码目录和 `--no-cache`，降低旧 BuildKit/浏览器缓存伪装成新版本的概率。
- 新增“疯狂海盗团2”式 BDMV 缺字幕+仅手动叶子、筛选结构一致性、多影片目录、整剧聚合、Web bundle 与响应头回归测试；状态 schema 仍为 10，不迁移现有 `/data`。

## 0.1.16

- 根治“缺中文字幕”目录筛选与操作卡数据口径分叉：当前文件夹统计、命中数和叶子操作卡统一从同一个原始媒体 scope 派生。
- 修复华语电影及其他仅手动影片在“缺中文字幕”筛选下进入目录后误显示空状态；操作卡继续提供下载、手动选择、上传和忽略。
- 目录树不再通过全库 unit key/path 二次交集决定叶子内容；仅负责子目录导航，逻辑叶子使用当前 scope 重建电影/整剧单位。
- 删除 v0.1.15 的临时 `singleMovieLeafUnits` 交集补丁，合并重复路径清理、包含、直接子目录、basename 和面包屑实现，并移除未使用的目录字段。
- HTML 入口响应改为 `no-store`，静态哈希资源仍使用 immutable；所有响应增加服务版本头，页面检测前后端版本不一致时明确展示。
- Docker 前端构建阶段接收 `APP_VERSION`，版本变化会使前端构建缓存失效；增加缺字幕+仅手动、已有字幕、BDMV、整剧、多影片目录、路径与缓存策略回归测试。
- 删除从未接入管理端鉴权的 `account_username`、密码哈希、盐值、配置密码字段及 `ValidateAccount` 死代码；旧数据库字段会被安全忽略，Provider 账号密码不受影响。
- 状态 schema 保持 10，不迁移或清空现有 `/data`。

## 0.1.15

- 修复媒体目录在筛选后点击单片文件夹只更新面包屑、下方内容却变为空白的问题。
- 单部电影的逻辑叶子目录直接渲染原有字幕操作卡，恢复自动下载、手动选择、浏览器上传和忽略入口。
- 兼容 NASTools/Kodi 将影片文件放在 `BDMV/STREAM` 等更深子目录的布局；真实分类目录和多影片合集仍按原方式逐层浏览。
- 增加目录视图兜底：当前范围已有筛选命中时，不再因直接层级映射差异返回空列表；新增叶子电影、配置根、多影片目录和剧集目录回归测试。
- 版本升级到 0.1.15；状态 schema 保持 10，无需迁移现有 `/data`。

## 0.1.14

- 删除“目录导入（兼容功能）”及运行时 Local Provider；不再创建或扫描 `/data/imports`，本地字幕统一使用单片/单集上传和整部剧批量上传。
- Provider 配置卡默认折叠，点击“编辑”后才展开详细字段；新增来源会自动展开，减少设置页长度。
- SubHD、ASSRT、OpenSubtitles 默认来源支持真正删除：配置持久化删除标记，运行时、健康状态及搜索/下载顺序同步移除；仍可新增同协议自定义来源。
- 内嵌字幕检测开启且正常时使用“有中文字幕/缺中文字幕”的并集口径；检测关闭或失败时自动退化为“已有外挂中文/缺外挂中文”，明确标记内嵌状态未知，避免把未检测误算为无字幕。
- 状态 schema 升级到 10，并增加默认 Provider 删除、重启持久化及中文字幕并集统计回归测试。

## 0.1.13

- 将媒体库“缺外挂中文”统一为“缺中文字幕”：仅当外挂中文字幕与可选择的内嵌中文字幕都不存在时才计入，任意一种存在即视为已有中文字幕。
- 后端 `missing_chinese`、当前目录统计、状态筛选、文件夹卡片、剧集汇总、缺失状态色全部复用同一判断；“已有外挂中文”和“内嵌中文”仍保留为独立来源统计。
- 载入 v0.1.12 媒体索引时立即从项目明细重算聚合数，无需删除缓存或先执行完整重建；增加外部、内嵌、两者同时存在和忽略项目的前后端回归测试。

## 0.1.12

- 将媒体目录读取改为持久化快照和后台任务：管理 API 立即返回上次索引，首次构建与手动刷新不再占用浏览器请求；页面轮询显示发现、处理、新增、变更、复用和删除进度，失败时保留旧列表。
- 新增增量媒体签名。普通刷新仍核对目录增删改，但只为变化项目重读 NFO、海报、外挂字幕内容和 ffprobe；提供需确认的完整重建入口。
- 定时扫描改为持久化增量尝试：只处理新增、发生变化或到期重试的视频；未找到、低分、下载和写入失败采用 6 / 12 / 24 小时退避，避免每个定时周期重复请求及刷相同失败记录。
- 概览“本次扫描视频”改为“本次实际处理”，只计本轮真正访问字幕源的视频；人工“立即扫描”可忽略退避时间强制复查，所有计数仍不跨扫描累计。
- 新增浏览器直接上传本地字幕 API 和管理页弹窗。电影/单集支持一个字幕或压缩包，校验、解包、编码转换后直接写入视频旁，无需先复制到 `/data/imports`。
- 电视剧和动漫新增整部剧批量上传：多选字幕或 ZIP 按 `SxxExx`、`Exx`、`第 N 集`、动漫 `- N` 映射，成功、失败和未匹配逐文件反馈；单文件/请求/解压总量均有限制。
- 手动下载、上传和按剧忽略会立即修补内存索引并保持当前文件夹、筛选、分页及展开状态，随后后台刷新持久化签名。
- “本地字幕库”在设置中重命名为“目录导入（兼容功能）”；新增媒体快照、重试退避、ZIP 剧集映射和 multipart 上传 API 回归测试，状态 schema 升级到 9。

## 0.1.11

- 统一搜索 API 保证空结果序列化为 `results: []`、Provider 错误为 `{}`；前端增加 `idle/searching/success/empty/partial/error` 状态机与空值归一化，成功、空结果、部分失败、请求失败和解析失败都会结束 loading。
- OpenSubtitles 搜索改为 IMDb、TMDB、moviehash、标题+年份、清理标题和宽松标题的渐进回退；每次只使用一种身份条件，中文语言覆盖 `zh-cn,ze,zh-tw`，手动搜索保留低分候选。
- 保留标准 Go HTTP Transport、自动 HTTP/2/HTTP/1.1 协商及脱敏诊断日志；新增真实 HTTP/2、Avatar 回退搜索、Mission 空结果与 JSON 契约回归测试。
- Provider 配置继续使用独立搜索/下载顺序，并增加拖动排序、单独检测和 SubHD 请求超时；下载失败仍自动尝试下一来源。
- 自定义 Provider 的显示名称与稳定 ID/协议类型彻底分离：名称可编辑且校验为 1～40 字符，新增项使用 UUID 风格 ID；搜索结果、任务和下载历史保存名称/type 快照，后续改名不会破坏旧记录。
- Provider 状态统一展示搜索、鉴权、下载链接和文件获取四段；不适用能力明确标记，界面先显示简洁错误，详细信息折叠展示，原始诊断仅进入日志。
- 任务 API 支持 `status` 与 `scope=latest-scan`，概览失败数按影响视频数解释，任务页同时显示记录条数和合并影响数。
- 媒体统计继续严格跟随当前目录/子目录范围，新增嵌套目录测试；已有外挂中文、缺少外挂中文、仅手动和忽略筛选保持独立。
- 状态 schema 升级到 8，自动迁移 Provider 名称快照及 SubHD 超时配置；更新管理 API 文档、OpenAPI 与 NAS 构建说明。

## 0.1.10

- 撤销 OpenSubtitles 的强制 HTTP/1.1 兼容 Transport：移除空 `TLSNextProto` 和 `ForceAttemptHTTP2=false`，恢复 Go 标准 TLS ALPN 协商，使 HTTP/2 响应始终交给 HTTP/2 parser，服务端不支持 h2 时自动回退 HTTP/1.1。
- OpenSubtitles 继续使用独立客户端；配置代理为空时明确忽略容器环境代理，填写应用代理时使用该代理，请求头、401 自动重新登录和安全诊断日志保持不变。
- 将 `HTTP/1.x transport connection broken: malformed HTTP response` 收敛为“HTTP 协议协商异常”，完整二进制/底层错误仅保留在日志，不再撑开字幕源状态页面。
- 媒体库右侧筛选说明移动到状态按钮上方，与左侧输入框说明处于同一行；移动端继续按单列自然排列。
- 新增真实 TLS HTTP/2 协商回归测试，同时覆盖标准请求头、401 重登录和 UI 安全错误文案。

## 0.1.9

- 新增 SubHD Web Provider，按 2026-08 公开网页流程实现搜索、详情页、下载准备页和临时文件获取；支持主/备用域名、可选 Cookie、单并发、可配置请求间隔与冷却，遇到验证码时明确停止而不尝试绕过。
- 字幕源配置升级为通用列表：支持新增/删除自定义 ASSRT、OpenSubtitles 和 SubHD 来源、启用/停用，以及相互独立的搜索顺序和自动下载顺序。
- OpenSubtitles 请求补齐 `Accept` 等与成功 curl 一致的请求头，使用专用 HTTP/1.1 transport；401 自动重新登录一次，并增加不泄露 API Key、密码、JWT 和临时链接的分段 HTTP 诊断。
- ASSRT 搜索及详情兼容 `sub.subs` 的数组和单对象两种上游 JSON 形态，修复单条搜索结果造成的反序列化失败。
- 修复字幕搜索报错后按钮仍显示“搜索中”；请求成功、部分失败、超时或异常都会结束 loading，并在失败状态保留具体原因。
- 概览失败数跳转任务页时携带最近扫描 ID 和失败筛选；扫描最终失败按每个视频记录一行，卡片数字与任务结果保持同一口径。
- 媒体页统计改为跟随当前浏览文件夹计算，“全部媒体”才显示全库数量。
- 新增可选 ffprobe 内嵌字幕轨检测及大小/修改时间缓存；可自动跳过带可选择内嵌中文字幕的视频，不对烧录硬字幕执行 OCR。
- 新增持久化手动忽略：电影按单片，电视剧和动漫按整部剧应用；忽略内容从媒体统计和自动扫描中排除，并可恢复。
- Docker 运行镜像加入 ffmpeg/ffprobe；状态 schema 升级到 7，同时保留旧配置、任务、下载记录和媒体目录。
- 增加 SubHD 当前页面解析、完整网页下载序列、ASSRT 单对象响应、OpenSubtitles HTTP/1.1/401、剧集忽略和媒体筛选回归测试。

## 0.1.8

- Docker 镜像默认监听容器内 80 端口，健康检查从 `SUBTITLEHUB_LISTEN` 动态提取端口；修复宿主机 `19036:80` 映射下持续显示 `unhealthy` 的假异常。
- ASSRT 搜索、详情和额度请求共用 3.2 秒节流器，控制在约 19 次/分钟，给同一 Token/IP 每分钟 20 次的上游限制留出余量。
- 搜索阶段的 ASSRT 509/30900、HTTP 429 和临时 5xx 也会打开来源熔断；暂停期内不再为后续视频重复请求同一故障来源。
- OpenSubtitles 下载重试、熔断耗尽后继续使用 ASSRT 或本地字幕；结果上限至少为每个来源保留一个候选，来源级故障后支持安全下限内的略低分跨源降级。
- 统一评分增加 IMDb/TMDB ID 一致与冲突规则，直接使用 NAS Tools 本地 NFO 标识改善同名媒体匹配。
- 修复媒体状态筛选未真正参与文件夹、电影和剧集列表渲染的问题；关键词、状态、目录汇总和展开剧集现在使用相同的过滤结果。
- 媒体统计新增 `auto_eligible_videos`，页面用“自动搜索范围”替代容易误解的“仅手动下载”，并单独显示仅手动处理数。
- 新增前端筛选测试、ASSRT 请求节流/搜索熔断测试、跨源低分降级测试、外部 ID 评分测试和动态健康检查脚本校验。

## 0.1.7

- OpenSubtitles 状态拆为搜索、账号鉴权、下载链接生成和字幕文件获取四段，可区分 `POST /download` 与临时文件/CDN 的故障。
- 临时文件 URL 的 502/503/504 直接对同一地址执行 1、3、8 秒退避重试，不重新申请下载链接；重试耗尽后仍进入来源熔断和跨来源降级。
- 补全下载链接响应、登录响应和缺少 Token 等非 HTTP 故障的阶段标记，避免状态页丢失故障位置。
- 外挂中文字幕检测增加可见的判断依据，并支持 UTF-16 BOM 与 `uchardet`/`iconv` 可识别的 GB18030、BIG5 等常见旧编码。
- 手动选择或一键下载成功后恢复媒体文件夹、视图、筛选、分页和剧集展开状态，并定位高亮刚更新的视频。
- 筛选结果为空时仍保留文件夹导航，增加清除筛选与返回上一级操作，避免成功下载后出现误导性的空白页。
- 修复源码包过滤规则误删 `cmd/subtitlehub/main.go`；新增可重复的源码打包脚本和压缩包入口文件校验。
- 移除 Dockerfile 的 BuildKit syntax 指令，补充 NAS 传统 builder 与独立 buildx builder 构建路径，绕开默认 BuildKit 的陈旧 ZFS 快照状态。

## 0.1.6

- 自动下载改为按统一评分依次尝试候选：首选失败后继续同源备用结果，并自动降级到其他字幕源。
- 为 502/503/504 增加 1、3、8 秒退避重试及约 90 秒下载熔断；熔断中的来源不参与自动下载搜索。
- HTTP 429 读取 `Retry-After` 并暂停对应来源；ASSRT 限流也进入同一降级流程。
- OpenSubtitles 将 API Key 搜索能力与用户名/密码/Bearer Token 下载能力分开；只配置 API Key 时明确显示仅搜索并从自动下载候选中排除。
- 字幕源状态增加搜索与下载能力明细，以及正常、部分异常、暂时不可用、待验证、未检测、未配置、停用状态。
- 主动连接检测不会把真实 `/download` 失败覆盖成正常；真实下载恢复成功后才解除对应故障状态。
- 扫描统计改为逐文件实时更新，前端扫描期间每 2 秒刷新；完成后保留本次结果，进程重启时清零。
- 同一轮扫描抑制同一字幕源的重复全局故障任务，避免 503/限流错误刷屏。
- 聚合结果达到数量上限时仍为每个可用字幕源保留至少一个高分候选，防止单一来源挤掉降级路径。

## 0.1.5

- 媒体字幕库默认改为逐层“按文件夹”浏览，并保留“全部媒体”分页视图，避免一次渲染整个媒体库。
- 服务设置增加容器端多选文件夹选择器；`/media` 只作为浏览入口，不能作为扫描根目录，全新安装不再隐式扫描 `/media`。
- 扫描严格使用明确配置的目录，重叠根目录按真实视频路径去重。
- 扫描、匹配、下载和失败计数改为最近一次扫描结果，不再跨定时任务累加同一批视频和错误；升级时清除旧累计值。
- 扩展 NAS Tools/Kodi NFO 展示字段，支持简介、标语、类型、评分、时长、首映日期和单集标题。
- 识别本地 `poster`、`folder`、`cover`、`fanart`、`backdrop` 及视频同名前缀 JPG/JPEG/PNG/WebP，并通过受限同源接口显示。
- 电影卡片和剧集卡片增加本地海报与简介；电视剧和动漫继续按整部剧聚合，不按每集平铺。
- 概览页增加“检测全部”入口，修复“待检测”却标记“正常”的状态矛盾，并缓存最近检测结果。
- 新增目录浏览与图片读取安全边界测试，以及显式目录、非累计计数、NASTools 元数据/海报回归测试。

## 0.1.4

- 废弃“文件名含汉字即排除”规则，改为目录级自动下载策略。
- 华语电影、电视剧和动漫默认仅手动下载；媒体列表仍统计字幕缺失，并保留单片/单集下载与手动选择。
- 支持配置额外的仅手动目录，以及分别允许华语电影、电视剧和动漫参与定时下载。
- 只读 NAS Tools/Kodi 风格 NFO：支持同名 NFO、`movie.nfo`、单集 NFO 和 `tvshow.nfo`。
- NFO 中的片名、原片名、年份、季集及 IMDb/TMDB ID 会用于媒体展示和字幕查询，不增加 TMDB 网络依赖。
- 电视剧和动漫继续按剧目聚合，按单集展示字幕状态和下载操作。

## 0.1.3

- 移除网易爆米花/ASSRT 客户端兼容接口、外部访问密钥及管理页接入面板；ASSRT 继续作为上游字幕源。
- 媒体字幕库改为按已配置媒体根目录和子目录分类显示。
- 电影继续单片展示；电视剧与动漫按剧名聚合为默认折叠的剧集卡片，展开后按季集显示紧凑列表和单集下载操作。
- 扩展剧集识别，支持 S01E03、E03、EP03、标题 - 03、第03集，以及 Season 01、S01、第1季目录。
- 新增“排除中文文件名视频”设置，并在 v0.1.2 升级时默认开启；媒体列表、单片下载和自动扫描统一执行。
- 被排除的视频不再计入“缺少中文字幕”，可通过“中文视频”筛选单独查看。
- OpenSubtitles 的 HTML 503 错误页不再写入任务记录，旧任务在升级时也会清洗为简洁中文；同时优化 401、403、429 提示。

## 0.1.2

- 新增媒体字幕库，读取已配置媒体目录并列出视频与现有外挂字幕。
- 新增“缺少中文字幕 / 已有中文 / 有字幕 / 全部”筛选和 50 项分页。
- 支持为单个视频自动匹配最高分字幕并直接保存到视频旁边。
- 保留手动搜索，并支持把选中的结果保存到指定视频旁边。
- 媒体路径在后端校验，禁止写入已配置媒体目录之外的位置。
- 新生成和重新生成的 SubtitleHub 访问密钥改为 32 位 ASSRT 兼容格式。
- 旧版 48 位密钥不会静默失效，管理页会提示用户主动重新生成。
- ASSRT 30900/HTTP 509 限流错误改为明确的中文提示。

## 0.1.1

- 移除会锁死整个页面的全局启动加载状态。
- 概览、设置、任务和下载记录改为相互独立的懒加载。
- 管理接口增加前端请求超时、局部错误提示和单独重试。
- 单个接口异常时，其他页面仍可进入并正常操作。
- 搜索、下载和字幕源检测使用独立的长任务超时。

## 0.1.0

- 首个可运行 Docker 版本。
- 提供网易爆米花可用的 ASSRT 兼容搜索、详情、配额和下载接口。
- 增加 ASSRT、OpenSubtitles、本地字幕源。
- 增加字幕评分、归档解压、编码转换和媒体目录扫描。
- 增加 Svelte 5 管理界面、SQLite 持久化与 amd64/arm64 构建。
