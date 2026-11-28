# SubtitleHub v0.2.24 架构

服务启动时从嵌入的 `index.html` 读取哈希 JavaScript 文件名，并通过响应头、健康检查和概览 API 暴露。前端同时比较服务版本、编译版本和当前 `import.meta.url`，因此移动端也能直接发现旧页面/新容器混用。

## 目标

SubtitleHub 是面向 NAS 的本地字幕管理服务：扫描已挂载媒体目录、识别现有外挂字幕、聚合多个上游字幕源，并把选中的中文字幕安全写到视频旁边。

~~~mermaid
flowchart TD
    A[Web 管理页] -->|Admin API| B[应用服务]
    B --> C[媒体目录索引]
    B --> D[字幕源管理器]
    D --> E[SubHD Web]
    D --> F[ASSRT]
    D --> G[OpenSubtitles]
    B --> K[浏览器本地上传]
    B --> L[外挂字幕管理]
    B --> H[评分与字幕处理]
    B --> I[(SQLite)]
~~~

## 模块

| 路径 | 职责 |
| --- | --- |
| `cmd/subtitlehub` | 生命周期、日志、HTTP 服务和优雅关闭 |
| `internal/server` | 管理 API、健康检查和静态页面 |
| `internal/app` | 配置迁移、媒体索引、任务、扫描、下载和统计 |
| `internal/providers` | SubHD Web、ASSRT、OpenSubtitles 及错误归一化 |
| `internal/matcher` | 视频名解析、分层判定和统一排序 |
| `internal/subtitle` | 解包、字幕选择、编码转换、时间轴粗校验与安全文件名 |
| `internal/store` | SQLite WAL 持久化 |
| `internal/webui` | 嵌入最终 Svelte 静态资源 |
| `web` | Svelte 5 + TypeScript 管理页面 |

## 媒体字幕库

1. `/api/admin/media` 只返回 `/data/cache/media-index.json` 的最近成功快照，不遍历 NAS；缺少索引时自动启动后台构建。
2. 视频与字幕按“同目录 + 同文件名前缀”关联；文本字幕先检查语言文件名标记，再抽样识别 UTF-8、UTF-16 和常见旧编码正文，并返回可见的检测依据。
3. 媒体索引 v5 以实际发现的视频 `path` 为唯一持久操作实体，为每个视频生成稳定 `id`，并持久化精确 Source；`directory_path` 只是可重建的描述字段，不能决定前端操作卡是否存在。
4. 前端直接从实际视频路径计算 `anchorPath`：普通电影使用视频目录；`BDMV/STREAM` 折叠到 `BDMV` 上一级影片目录，`VIDEO_TS` 同理；剧集逐集保留真实路径，并将 `Season 01`、`S01` 或 `第1季` 等技术层折叠到剧目目录。
5. 文件夹节点只负责定位实际视频。电影操作主键固定为视频路径；电视剧/动漫可按 `series_key` 聚合显示，但展开后的每个下载、上传、字幕管理动作仍携带具体视频路径。后端返回的旧目录字段即使错误，也不能静默丢弃媒体实体。
6. 每次目录、状态或关键词变化只调用一次 `buildMediaPageModel()`；当前 scope、七项统计、目录节点、筛选命中、分页和操作卡从同一批后端项目生成并作为一个不可变模型提交。
7. 电影保持单片卡片，剧集按 `media_id` 合并；剧集明细使用原生 `details/summary` 展开，不维护可能与重算单元脱节的前端展开映射。展开后只显示当前筛选命中的集，仍保留单集自动下载和手动选择。
8. 手动保存或浏览器上传成功后，后端先修补内存索引，前端恢复实体、文件夹、视图、筛选和分页；后台随后核对持久化签名。
9. ffprobe 在一次调用中读取整秒 Duration，并按设置选择是否同时读取可选择的内嵌字幕轨；结果按视频路径、大小、mtime 和 probe 版本缓存，不对烧录字幕做 OCR。
10. 媒体缺失口径统一为“无外挂中文且无内嵌中文”；外挂、内嵌任意一种存在即不属于 `missing_chinese`，两种来源仍分别保留统计。
11. 忽略规则在统计与扫描前应用。电影规则保存视频路径，电视剧和动漫保存 `series_key`，因此整部剧一次忽略/恢复。
12. 后台增量刷新先轻量收集视频与相关 sidecar 的大小/修改时间签名；媒体身份算法版本同时进入设置指纹。签名未变且身份版本一致才复用旧 `MediaItem`；索引/身份版本变化会完整重建。
13. 每次目录点击生成 `nav_id` 并异步写入 `MEDIA_BROWSER_NAV/API/STATE/RENDER`。诊断失败不影响正常页面；只有理论操作行与实际 DOM 行不一致时才记录候选媒体详情。
14. 配置中仍存在但暂时不可访问的媒体根沿用最近可信条目和签名，避免 NAS 挂载抖动触发缓存清空；明确删除配置根才会清理对应状态。

媒体发现支持 `.mkv/.mp4/.avi/.mov/.m4v/.ts/.m2ts/.wmv/.flv/.webm/.iso/.rmvb/.rm/.mpg/.mpeg`，统一按小写扩展名判断。`.vob` 不进入普通白名单：完整 DVD 必须先把 `VIDEO_TS` 建成一个逻辑实体并选择主标题，不能逐个索引分段文件。

媒体列表最多返回 20,000 个视频。前端按 30 个“电影/剧集单元”分页，因此一部包含大量单集的剧不会占满整页。

## 目录策略与本地元数据

- 状态版本 12 包含目录策略、内嵌字幕缓存、按视频大小与 mtime 校验的 MovieHash 缓存、媒体忽略规则、增量扫描重试记录、最近扫描 ID、独立的字幕源搜索/下载顺序、Provider 快照，以及字幕下载分数、目标视频和删除时间。
- 显式仅手动目录优先级最高；其后按目录名识别华语电影、电视剧和动漫，外语电影为普通电影。
- 华语电影、电视剧和动漫默认不参与定时自动下载，但仍计入缺少字幕并允许所有手动操作。
- 文件名是否包含汉字不再影响策略，避免中文译名的外语电影被误判。
- SubtitleHub 不连接 TMDB。它只读 NAS Tools/Kodi 已生成的同名 NFO、`movie.nfo`、单集 NFO 和 `tvshow.nfo`。
- NFO 中的本地标题、简介、标语、类型、评分和时长用于展示；原片名、年份和季集用于搜索。剧集在每次搜索前分别读取 `tvshow.nfo` 的系列 ID 与单集 NFO 的 episode ID，这些层级只进入运行时请求，不改变媒体索引格式。
- 媒体卡片读取同目录的 `poster`、`folder`、`cover`、`fanart`、`backdrop` 及视频同名前缀图片。图片通过受限同源接口提供，不读取 NFO 中的远程图片 URL。

## 搜索与下载

Provider 的 HTTP 状态、鉴权、限流和专有流程仍由各实现解释；共用的传输层 helper 只分类 TLS/x509、DNS、超时及连接拒绝/重置。API 返回脱敏后的可操作文案，原始 cause 保留在不记录 Authorization、Cookie 或密码的服务日志中，单个来源失败仍作为 partial provider error 隔离。

1. 管理页提交视频文件名或手动查询；指定媒体存在 NFO 时，优先使用原片名和外部 ID。
2. 手动搜索并发请求所有已启用且具备搜索能力的上游；OpenSubtitles 在 MovieHash 可用时先查 hash，剧集随后按单集 IMDb/TMDB、系列 IMDb/TMDB、标题逐级回退，电影保持 IMDb、TMDB、标题顺序。跨 Provider 合并只执行一次统一排序：Identity Grade、同等级 MovieHash、Release Compatibility、Quality、Rating、DownloadCount，SearchOrder / DownloadOrder 只在全部质量证据相同时作为最终 tie-break。自动下载还会预先排除未配置下载能力或正处于熔断期的来源。
3. 匹配器按片名、季集、年份、同层 IMDb/TMDB ID、语言、格式和可信来源评分；不同层或未知层的剧集 ID 保持中性。Provider 的 `match_method` 只描述检索路径，matcher 的真实判断通过共用评分判定的 `identity_fit` 独立输出。MovieHash 精确命中作为强排序证据但不增加分数，明确身份冲突始终优先。Source、Resolution、Release Group 与保守解析的 Edition/Cut 共用 `releaseFit`，并以结构化 `release_fit` 同步给前端。手动搜索不删除低分结果，自动下载才应用 minimum_match_grade，并排除 Reject 和明确 release conflict，保持统一顺序。
4. 结果总量受限时仍为每个来源保留排序靠前的候选，避免单一来源挤掉降级路径。
5. 下载按分层质量顺序依次尝试；单个候选失败后尝试同源备用结果，来源级故障则直接切换其他来源，并允许同一 Grade 门槛内的合格降级候选。
6. 下载成功后执行归档解包、格式选择和 UTF-8 转换。归档条目、字幕候选、解压总量、临时磁盘、外部命令输出和执行时间均有硬上限；ZIP 单遍选择最佳候选。
7. 写入媒体目录前验证真实路径，使用同目录临时文件和原子重命名。

扫描状态仍保存在现有 SQLite 单行 JSON 中，但一次扫描上下文内的任务、退避、MovieHash 和下载变更会合并为结束时的一次刷新；取消与错误返回同样刷新，独立管理操作继续即时持久化。`/data/downloads` 的普通文件由最近 500 条下载历史引用治理，仅在启动和新保存后清理，不使用后台 ticker。

浏览器本地上传不经过 Provider：multipart 请求先验证目标视频位于配置根目录，再限制请求/文件/解压大小，执行相同的归档选择、编码转换和字幕格式校验。电影/单集直接落盘；整部剧将多选文件或 ZIP 条目按季集标记映射到相同 `series_key` 的视频。v0.1.14 起已移除旧 `/data/imports` Provider。

OpenSubtitles 使用独立的标准 Go HTTP Transport，由 TLS ALPN 自动协商 HTTP/2 或 HTTP/1.1，不手工覆盖 `TLSNextProto`。应用代理为空时不继承容器环境代理，填写应用代理时才使用该地址。非 2xx 响应先经过统一读取器；HTML 错误体会被丢弃，502/503/504、429、401 和 403 再转换为保留状态码和链路阶段的结构化中文错误。下载链路分为账号鉴权、下载链接生成和字幕文件获取；临时字幕文件 URL 会直接重试同一地址，避免重复执行 `POST /download`。下载临时故障采用 1、3、8 秒退避，随后熔断约 90 秒；429 使用 `Retry-After`。API Key 只构成搜索能力，自动下载还要求账号密码和 Bearer Token。

ASSRT 的搜索、详情和额度接口共享进程内节流器，相邻请求至少间隔 3.2 秒（约 19 次/分钟）。搜索阶段的 509/30900、429 与临时 5xx 同样打开来源级搜索熔断，后续视频在暂停期内直接跳过该来源，不继续消耗请求配额。

SubHD 没有被当作正式 API：Provider 解析当前搜索卡片，以同一个 Cookie Jar 依次访问详情页、`prepare-download`、下载页与 `api/sub/down`，最后获取站点返回的临时文件。各镜像逐个降级，整套操作固定单并发，并使用独立的请求间隔、超时和冷却配置；HTTP 429/5xx 或人机验证会进入冷却。Provider 不实现验证码绕过。

字幕源状态分别记录搜索、账号鉴权、下载链接生成和字幕文件获取。真实下载结果具有最高优先级，因此 `/infos/user` 正常不会覆盖已观测到的 `/download` 或临时文件服务器 503。

## 自动扫描

- 全新安装不设置隐式扫描目录；`/media` 只供文件夹选择器浏览，`/` 与 `/media` 均不能保存为扫描根目录。
- 每轮先使用媒体索引核对 `media_roots` 中明确配置的具体目录；父子重叠根归一为最小有效遍历集合，同一路径只建立一个 MediaItem，删除仍被父根覆盖的冗余子根不会移除媒体。
- 视频大小或 mtime 变化会主动失效 ffprobe 与 MovieHash cache；NFO、外挂字幕和 artwork 仅更新 MediaItem，不触发视频二进制相关重算。Duration 不进入 matcher。
- 跳过隐藏目录、NAS 回收站和快照目录。
- 跳过仅手动目录，以及默认仅手动的华语电影、电视剧和动漫。
- 已存在中文字幕时跳过。
- 媒体被手动忽略时在计数前跳过；启用内嵌字幕检测后，带可选择内嵌中文字幕轨的视频也可跳过。
- 最高分达到阈值后，写为 `视频名.zh-CN.格式`。
- 同一时间只允许一个扫描任务。
- 自动扫描只处理新增、签名变化或 `next_retry_at` 已到的视频；未找到、低分、下载或写入失败分别按 6、12、24 小时阶梯退避。媒体/sidecar 签名或 Provider/匹配配置变化会使旧记录失效。
- 人工“立即扫描”忽略退避时间，用于主动复查当前自动范围；仍遵守仅手动、忽略、已有外挂中文和内嵌中文策略。
- 扫描开始时清零本轮计数；`scanned_videos` 只统计真正访问字幕源的项目，每处理一个视频立即更新，结束时保存最终值，进程重启再次清零。
- 同一来源的全局下载故障会立即熔断并让后续候选降级；同类失败可在一轮任务中合并，`occurrences` 和 `targets` 保留受影响视频口径。

## 外挂字幕管理

字幕清单从当前媒体索引的 `MediaItem.Subtitles` 生成，再按规范化保存路径关联下载记录和历史成功任务。新记录保存 Grade、Release Level 与关键证据快照；旧记录仅保留历史评分语义，不从旧分数推断 Grade，未知值不会伪装成零分。

删除操作使用服务端双重校验：请求目标必须仍存在于当前媒体索引并关联指定视频，视频必须通过已配置媒体根目录验证，字幕必须与视频同目录同名、是普通文件且不是符号链接。文件操作由独立互斥锁串行化；成功后下载历史仅写入 `deleted_at`，不会抹除审计记录，并同步修补内存索引、清除对应扫描退避、触发后台增量刷新。

## 持久化

SQLite 使用 WAL、NORMAL synchronous 和 busy timeout。配置、文件引用、任务、下载记录、扫描重试记录与计数器作为带版本号的 JSON 状态保存。媒体索引 v5 使用同目录临时文件、Sync、Close 与原子 Rename 写入 `/data/cache/media-index.json`；截断 JSON、版本不兼容、核心字段缺失或签名不一致统一记录 `MEDIA_INDEX_INVALID action=rebuild` 后重建，不影响主配置数据库。Provider 的可编辑显示名称不作为主键；文件引用、任务与下载历史保存操作发生时的名称快照，后续改名不会破坏历史解释。

任务 `type` 使用 `scan/download/media-download/upload` 明确区分扫描、自动下载、手动下载与本地上传；`status` 支持 `running/success/partial/failed`。新任务可以保存结构化 `summary` 与 `targets`，旧任务的 `message/target` 继续兼容。Web 桌面端用表格，760 px 及以下将相同数据投影成卡片，不改变 API 数据口径。

所有对外必需集合在存储迁移、克隆和 API 边界保证为空数组而非 `null`，前端再集中 normalize。媒体、任务和下载卡使用局部渲染边界；一个异常实体只产生脱敏 `WEB_UI_RENDER_ERROR` 并替换本卡，不影响相邻实体或页面导航。

数据上限：

- 文件引用 3000 条
- 任务 500 条
- 下载记录 500 条

## 容器构建

Dockerfile 分三阶段：

1. Node 24 Alpine 先按 lockfile 安装依赖并执行 Svelte 检查和前端测试；`APP_VERSION` 只进入 Vite production build。npm 下载目录使用 BuildKit cache mount，但每次仍由 `npm ci` 正式生成 `node_modules`。
2. Go 1.26 Alpine 使用 CGO 和 SQLite 开发库执行 test、vet 和 production build；三步共享 BuildKit Go build cache。源码包内的 `internal/webui/dist` 不进入 Docker context，Go embed 只接收本次 frontend stage 的输出。
3. Alpine 运行镜像先安装稳定运行依赖并创建低权限用户，版本参数只进入最终二进制、OCI label 和相应元数据；默认监听容器内 80 端口。

容器支持 PUID、PGID 和 UMASK，由入口脚本把进程降权到指定 NAS 用户。健康检查从 `SUBTITLEHUB_LISTEN` 提取端口，因此修改内部监听端口时不需要再同步修改 Dockerfile。

正式 Dockerfile 使用 BuildKit cache mount，因此要求 BuildKit/buildx，不支持 `DOCKER_BUILDKIT=0` legacy builder。正常构建复用 cache；cold validation 显式使用 `--no-cache` 禁用镜像 layer reuse，但 cache mount 仍由 builder 独立管理。正式 Dockerfile 始终保留完整测试门禁，不依赖私人 Builder。

`scripts/docker-fast.sh` 是与正式路径隔离的 NAS/local 候选镜像加速器，只依赖 `/bin/sh`、Docker 和系统基础文件命令，不要求 NAS 安装 make。它要求同一源码 revision 已先通过正式 `make verify`，随后在 `wstxwd007/subtitlehub-builder:node24-go1.26-v1` 容器内重新安装 lockfile 依赖、生成 fresh Vite production bundle，再用 Go 1.26、CGO、当前版本 ldflags 临时输出 `.build/subtitlehub`。`make docker-fast` 仅向该脚本传递现有 Make 变量，不复制构建实现。

`Dockerfile.fast` 只接收脚本准备的临时 runtime context：当前二进制、entrypoint、healthcheck 和 Dockerfile。classic builder 负责 Alpine runtime 依赖、用户/组和镜像元数据，不执行 npm、前端测试、Go test/vet 或源码编译。脚本使用退出 trap 清理 `.build`、`web/node_modules` 和 `web/.svelte-kit`，但保留当前正式 production bundle。该路径用于绕过特定 NAS BuildKit/ZFS、overlayfs 兼容问题，不能作为正式验证通过的依据；官方 Dockerfile、`make verify` 和 `scripts/package-source.sh` 均不依赖私人 Builder。源码打包继续包含正式 production bundle，并排除 `.build`、node_modules、二进制和临时缓存。

## 安全边界

- 管理 API 假定运行在可信局域网，不应直接暴露公网。
- 上游响应、下载文件和归档解包内容均有大小限制。
- 浏览器上传和所有媒体写入都会验证真实路径不能逃出配置目录。
- 外挂字幕删除还要求当前索引关联、同目录同名普通文件且非符号链接；删除历史保留。
- 文件夹浏览 API 只暴露 `/media` 与已配置媒体根目录；本地图片 API 只允许已配置根目录内、受支持格式且不超过 25 MiB 的文件。
- 文件名清除路径分隔符、控制字符和 NAS 不兼容字符。

## v0.2.24 判定边界

`matcher/grading.go` 集中生成身份 Grade、片源语义级别和内部 Quality Rank。Grade 不读取 legacy Score；`IsAutoDownloadEligible` 是扫描、一键下载和 fallback 的统一资格入口。

电影 exact ID 可消解年份元数据差异，但不能消解另一个明确同层 ID 冲突。剧集年份差异仅作诊断，季集冲突仍是硬排除。MovieHash 只在同一有效身份等级内优先，不覆盖身份或明确 Edition/Source 冲突。

旧配置通过 additive normalize 迁移 minimum_match_grade；旧历史不重算。StateVersion=12 保持，mediaIndexVersion=6、mediaIdentityVersion=3；v5 索引自动重建，已有有效普通视频重型缓存保留，无需删除 /data。
