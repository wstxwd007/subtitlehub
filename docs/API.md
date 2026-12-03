# SubtitleHub v0.2.24 API

## v0.2.24 原盘与失败证据补充

`Task` 新增 additive `identity_fit`、`release_fit`、`match_grade_reasons`（始终为数组）；有候选的失败/成功任务均保存最相关或实际尝试候选快照。无候选保持 Grade 缺失，不根据 legacy `score` 反推等级。合并失败不会用空字段清除已有快照。`DownloadRecord.identity_fit` 与 `release_fit` 使用 SearchResult 相同结构。完整字段见 OpenAPI。

BDMV 的 MediaItem 仍为 `kind=movie`，新增 `container_kind=bluray_bdmv`、`disc_path`、`playlist_path`、`selected_playlist_id`、`playlist_selection_status`、有界 `playlist_candidates`、有序 `clip_paths`、`movie_hash_eligible` 和 `disc_diagnostic`。普通文件为 `container_kind=file`。所有集合为空时为 `[]`。BDMV 的 ID/MediaID 锚定盘目录，`path` 仅为索引验证过的当前物理 M2TS 操作锚点，切换程序可能改变该锚点但不改变逻辑 ID。

`POST /api/admin/media/bluray/select-playlist` 请求示例：

```json
{"media_id":"movie_由索引返回的稳定ID","playlist_id":"00100"}
```

仅允许已索引原盘及当前有效候选 ID；未知字段（包括 `disc_path`、`playlist_path`）返回 400，无效/过期选择返回 422。成功返回更新的 MediaItem。人工选择保存在 media-index；片段/MPLS/相关 CLPI 变化或消失使选择失效，需要重新确认，同时原扫描退避记录失效。

现有 download/save/upload/ignore/subtitles/delete API 保留 `video_path`，BDMV 必须传当前索引 `path`，不得传目录或任意其他片段。未确认主影片时搜索、下载、保存、上传和删除拒绝，忽略可作用于稳定逻辑电影。字幕默认保存电影外层目录；根直接为 BDMV 时限制在根内。参见 [BDMV 使用与安全边界](BDMV.md)。

`SearchRequest.VideoSource`/`VideoResolution` 是仅服务端赋值的运行时上下文，不接受外部 JSON 字段，不改变 Provider 配置或评分模型。

v0.2.24 仅提供同源 Web 管理 API。网易爆米花/ASSRT 客户端兼容接口和外部访问密钥已经移除；ASSRT 仍是可选的上游字幕源。

管理 API 默认用于可信局域网，公网部署必须由反向代理增加认证与 HTTPS。

所有响应均包含 `X-SubtitleHub-Version` 与 `X-SubtitleHub-Web-Bundle`。`/healthz` 和 `/api/admin/overview` 也分别返回 `version`、`web_bundle`；前端用它们检测浏览器是否仍在运行旧版本或旧哈希资源。

Provider 检测失败时，`search_message`、`download_message` 等能力字段返回脱敏后的具体原因，例如 TLS 证书、DNS、连接或超时诊断；汇总 `message` 继续表达整体状态，不保证与能力字段完全相同。

## v0.2.25 开发分支：配置和凭据接口

本节适用于 Module C 修订后的开发源码，尚未取得正式 Candidate 验收。

- `GET /api/admin/config` 返回 `revision`、公开设置、脱敏地址和 `*_configured` 状态；URL 中的 UserInfo、已识别的敏感 Query 参数和 Fragment 从展示值移除，不再产生可误写入的 `[REDACTED]` 占位符。
- `PUT /api/admin/config` 只接受 `revision`、`settings` 和 `providers` 的普通配置字段（完整公开配置）。不接受 GET 对象中的 `*_configured`、`proxy_credentials_configured` 或任何 Provider 凭据字段。旧客户端必须先升级到同版本前端。
- 普通保存保持同一 Provider 类型及网络 Origin 下的现有字段凭据；类型、协议、主机、端口或备用地址 Origin 集合发生变化时，旧凭据不再继承。URL 内凭据只在原公开 URL 不变或同 Origin、同路径的公开 Query 编辑中保留。备用地址只按唯一公开地址匹配，不能按数组下标继承。删除 Provider、停用代理（空代理地址）属于显式删除配置。
- `GET /api/admin/providers/credentials` 返回同一快照的 `revision` 与凭据配置状态。`PUT /api/admin/providers/{id}/credentials` 接收 `revision`、`field`、`action`（`replace` 或 `clear`）、`value`（替换时必填，清除时不提交）。普通保存表示 Keep；两种显式操作与普通保存统一检查 Revision，过期请求返回 HTTP 409。
- 字段：SubHD `cookie`；ASSRT `token`；OpenSubtitles `api_key`、`username`、`password`；对应类型的自定义 Provider 使用相同字段。另支持 `base_url` 和 `mirror_url_N`（从 0 开始，按当前 Revision）；特殊 ID `@proxy` 的字段 `url` 操作代理 URL 凭据。
- URL 凭据必须先保存公开地址，然后提交包含真实凭据的完整 URL，公开地址须与已保存地址一致。清除 URL 凭据保留公开地址。主地址和代理提供独立前端操作；备用地址 URL 凭据可通过专用 API 操作。任意不受识别规则覆盖的 URL 路径或参数可能包含敏感信息，不应把秘密编码在普通地址字段中。
- 所有更新在持久化成功后才替换运行时 Provider Manager；失败不推进 Revision。

## v0.2.25 R3 首次管理员初始化

`GET /api/auth/status` 返回 `initialized`、`setup_available`、`authenticated` 与当前有效会话的 `csrf_token`，不返回激活码或摘要。`POST /api/auth/setup` 仅接受同源 `Origin` 和 JSON（最大 8192 字节），字段为 `code`、`password`、`confirm_password`，成功返回 `data.initialized=true`，不创建会话；随后使用普通登录接口。无效码返回 401，过期、尝试上限、已有账户或未启用返回 409，密码或 JSON 无效返回 400，错误 Content-Type 返回 415，跨来源返回 403，持久化失败返回 500。激活码只能从本地容器启动日志获取，不能通过 HTTP 刷新。详见 [ADMIN_AUTH.md](ADMIN_AUTH.md)。

## v0.2.26 管理员修改密码

`POST /api/auth/password` 要求有效会话、同源 Origin 和 CSRF Token，以及 JSON 字段 `current_password`、`password`（新密码）、`confirm_password`（确认新密码）。旧版仅传 `password` 的请求被拒绝。密码至少 12 个字符、最多 1024 UTF-8 字节；请求最大 24 KiB。当前密码错误返回 422，输入不完整或不一致返回 400，会话无效返回 401，来源或 CSRF 错误返回 403，限流返回 429，非 JSON 返回 415。账户全局每 15 分钟最多 5 次被接纳的密码验证尝试；成功后撤销全部会话并清除当前 Cookie，返回 `data.authenticated=false`。持久化失败返回 500。CLI 恢复不变。

## 通用响应

成功：

~~~json
{ "ok": true, "data": {} }
~~~

失败：

~~~json
{ "ok": false, "error": "错误说明" }
~~~

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 容器健康检查 |
| GET | `/api/admin/overview` | 统计、字幕源状态和最近任务 |
| GET | `/api/admin/config` | 获取服务与字幕源配置 |
| PUT | `/api/admin/config` | 保存配置并热更新字幕源 |
| POST | `/api/admin/search` | 聚合搜索并返回身份等级和片源适配 |
| GET | `/api/admin/media` | 立即返回最近一次媒体索引快照；不会在请求内遍历目录 |
| POST | `/api/admin/media/refresh?full=0` | 启动后台增量刷新；`full=1` 完整重建 |
| GET | `/api/admin/media/refresh` | 查询后台媒体刷新进度 |
| GET | `/api/admin/directories?path=...` | 浏览文件夹选择器允许访问的容器目录 |
| GET | `/api/admin/media/image?path=...` | 读取已配置媒体目录内的本地海报或背景图 |
| POST | `/api/admin/media/download` | 按分层质量顺序依次尝试并把首个成功字幕保存到视频旁边 |
| POST | `/api/admin/media/save` | 把手动选中的搜索结果保存到指定视频旁边 |
| POST | `/api/admin/media/upload` | 直接上传当前视频或整部剧的本地字幕 |
| POST | `/api/admin/media/ignore` | 忽略或恢复单部电影/整部剧 |
| POST | `/api/admin/media/browser-event` | 同源 Web 页面写入媒体浏览关联诊断事件 |
| POST | `/api/admin/ui/render-error` | 写入单个组件的脱敏渲染错误，不影响其他卡片 |
| GET | `/api/admin/subtitles` | 获取当前外挂字幕清单、来源和匹配等级/历史评分 |
| POST | `/api/admin/subtitles/delete` | 删除当前索引确认关联的外挂字幕 |
| POST | `/api/admin/download` | 把手动搜索结果保存到 `/data/downloads` |
| POST | `/api/admin/scan` | 启动一次媒体扫描 |
| GET | `/api/admin/tasks?status=failed&scope=latest-scan` | 获取任务记录，可按状态和最近一次扫描筛选 |
| GET | `/api/admin/downloads` | 获取下载记录 |
| POST | `/api/admin/providers/test` | 主动检测已启用字幕源 |
| POST | `/api/admin/providers/{id}/test` | 单独检测一个字幕源 |

## 统一字幕搜索

`POST /api/admin/search` 的空结果契约固定为数组和对象，不会返回 `null`：

~~~json
{
  "ok": true,
  "data": {
    "results": [],
    "provider_errors": {},
    "provider_names": {
      "opensubtitles": "OpenSubtitles",
      "assrt": "我的 ASSRT 备用源"
    },
    "minimum_match_grade": "a",
    "minimum_score": 70
  }
}
~~~

OpenSubtitles 搜索优先尝试 MovieHash；电影继续回退 IMDb、TMDB 和标题，剧集回退单集 IMDb/TMDB、系列 IMDb/TMDB 和标题。一次请求不会同时叠加多种身份条件，任一策略非空即停止。结果的 `match_method` 只表示 Provider 实际采用的 `moviehash`、`imdb`、`tmdb` 或 `title` 检索路径，不代表 matcher 已确认身份匹配。媒体搜索可传入 `video_path`，服务端会校验真实视频路径、重新读取对应 NFO 身份层级，并按文件大小和 mtime 复用或计算 MovieHash；失败时继续既有搜索。中文请求至少覆盖 `zh-cn,ze,zh-tw`。响应中的 `minimum_match_grade` 与 `minimum_score` 来自同一次搜索设置快照；新 UI 以 Grade 分层展示，`minimum_score` 仅用于旧客户端兼容。

`identity_fit` 将 matcher 的实际判断结构化输出：`title` 为 `similar/none/unknown`，IMDb、TMDB、年份、季数和集数为 `exact/conflict/unknown`，`strong_conflict` 直接来自 matcher 当前强冲突判断。跨 series/episode 身份层级保持 `unknown`；`title=none` 仅表示当前文本没有直接 token 相似证据，不单独断言影片错误。该对象与分数及中文 `score_reasons` 共用后端判断，前端不复制身份规则或解析原因文本。

每个结果还包含结构化 `release_fit`：`source` 为 `exact/family/conflict/unknown`，`resolution` 为 `exact/conflict/unknown`，`release_group` 为 `exact/different/unknown`，`edition` 为 `exact/conflict/unknown`。Edition 仅从真实视频路径及 Provider 已有 release/file name/title 保守解析；一致 +4、冲突 -10、未知中性。前端直接消费结构化证据，不解析中文评分原因。

### v0.2.24 分层判定契约

- `match_grade`：`s/a/b/c/reject`，直接由身份证据组合生成，绝不从 Score 分段。
- `match_grade_reasons`：始终为数组，空值为 `[]`。
- `identity_fit.title_strength`：`exact/high/medium/low/none/unknown`；`title_similarity` 是 0～100 的标题相似证据，不是总分。
- `release_fit_level`：`exact/good/compatible/unknown/mixed/conflict`。只有 Source 一致为 compatible；Source+Resolution 一致为 good；多个强/中证据一致为 exact。缺失中性，分辨率/发布组差异为 mixed，Edition/Source family 明确冲突为 conflict。
- 排序：Grade → 同等级 MovieHash → Release Level → 字幕偏好/质量 → Rating → DownloadCount → Provider priority → 稳定原始顺序。
- 电影同层 ID 冲突为 Reject；无精确 ID 锚点的可比较片名+年份冲突也为 Reject。剧集季/集及同层 ID 冲突为 Reject，年份差异不单独排除。精确 ID 不会被年份差异推翻，但另一个同层 ID 冲突仍为 Reject。
- 自动下载通过统一 helper 验证 Grade ≥ `minimum_match_grade`，且非 Reject、非明确片源 conflict；mixed 仍可 fallback。失败不会降低门槛。
- `score/score_reasons` 仅保留兼容，新 UI 不显示大号总分，不解析中文加减分流水账。

保存设置用 `settings.minimum_match_grade`，默认 A。旧配置缺少该字段时，仅配置迁移按 90～100→S、70～89→A、50～69→B、1～49→C、无效→A。保存后兼容分值为 S90/A70/B50/C1，StateVersion 仍为 12。

新 FileRef/下载记录保留 Grade、Release Level 和关键 evidence 快照。旧记录没有 Grade 时显示“历史评分 xx”，不伪造等级。本地上传不制造 matcher 证据。

## 媒体字幕库

`GET /api/admin/media`

关键返回字段：

~~~json
{
  "ok": true,
  "data": {
	"index_ready": true,
	"index_stale": false,
	"refreshing": false,
	"refresh": { "running": false, "phase": "complete" },
	"embedded_detection_enabled": true,
	"embedded_detection_error": "",
    "total_videos": 28,
    "with_chinese_subtitle": 18,
    "missing_chinese": 10,
    "manual_only_videos": 3,
    "auto_eligible_videos": 25,
    "items": [
      {
        "path": "/media/tv/Show/Season 01/Show.S01E03.mkv",
        "root": "/media/tv",
        "relative_path": "Show/Season 01/Show.S01E03.mkv",
        "directory": "Show",
        "directory_path": "/media/tv/Show",
        "kind": "episode",
        "series_key": "/media/tv/show|show",
        "series_title": "Show",
        "season": 1,
        "episode": 3,
        "category": "tv",
        "manual_only": true,
		"ignored": false,
		"ignore_scope": "series",
		"duration_seconds": 124,
		"has_embedded_subtitle": true,
		"has_embedded_chinese_subtitle": true,
		"embedded_detection": "ffprobe：中文语言标签",
		"embedded_subtitles": [
		  { "index": 2, "codec": "ass", "language": "zho", "title": "简体中文", "chinese": true }
		],
        "original_title": "Example Show",
        "tmdb_id": "12345",
        "metadata_source": "/media/tv/Show/tvshow.nfo",
		"overview": "本地 NFO 中的剧集简介",
		"genres": ["剧情"],
		"rating": 8.7,
		"poster_path": "/media/tv/Show/poster.jpg",
        "has_subtitle": true,
        "has_chinese_subtitle": true,
        "subtitles": [
          {
            "name": "Show.S01E03.zh-CN.srt",
            "path": "/media/tv/Show/Season 01/Show.S01E03.zh-CN.srt",
            "format": "srt",
            "language": "zh-CN",
            "chinese": true,
            "detection": "字幕内容（UTF-8）"
          }
        ]
      }
    ]
  }
}
~~~

`kind=movie` 的项目在 Web 页面按单片显示；`kind=episode` 的项目按 `series_key` 聚合。`path` 是所有媒体操作的唯一锚点。`directory` 和 `directory_path` 只用于展示、兼容和诊断；Web 的目录范围与操作实体均从真实视频 `path` 计算，旧目录元数据不能过滤掉操作卡。

`category` 为 `movie`、`chinese_movie`、`tv` 或 `anime`。`manual_only=true` 只表示定时扫描不会自动下载；如果外挂与内嵌中文字幕均不存在，项目仍计入 `missing_chinese`，并允许调用单片/单集下载接口。`auto_eligible_videos + manual_only_videos = total_videos`。显式 `manual_only_directories` 优先级最高，华语电影、电视剧和动漫默认仅手动。

若 NAS Tools 已生成同名 NFO、`movie.nfo`、单集 NFO 或 `tvshow.nfo`，返回值会包含可用的本地元数据。服务还会识别 `poster`、`folder`、`cover`、`fanart`、`backdrop` 及视频同名前缀的 JPG/JPEG/PNG/WebP。NFO 和图片只读，读取失败会自动退回文件名解析和占位图，不影响媒体列表。

`duration_seconds` 是 ffprobe 返回的容器时长四舍五入到整秒后的值，缺失或零表示未知；它仅作为媒体基础 metadata，不参与字幕评分。Duration 与可选择内嵌字幕轨共享同一次 ffprobe 和相同的路径/大小/mtime cache；烧录进画面的硬字幕不做 OCR。

`has_chinese_subtitle` 仅表示视频旁存在关联的**外挂**中文字幕。外挂字幕先按 `.zh`、`.chs`、`.cht` 等文件名标记判断，再抽样读取文本正文；`detection` 会返回“文件名标记”或“字幕内容（UTF-8/UTF-16/GB18030/BIG5 等）”。启用 `detect_embedded_subtitles` 后，`embedded_subtitles` 由上述统一 ffprobe 返回可选择的内嵌字幕轨。

当 `embedded_detection_enabled=true` 且 `embedded_detection_error` 为空时，`missing_chinese` 使用合并口径：仅统计 `has_chinese_subtitle=false` 且 `has_embedded_chinese_subtitle=false` 的有效媒体。若检测未开启或不可用，内嵌状态属于未知，前端会把同一数字标为“缺外挂中文”，不能解释为确认没有中文字幕。`with_chinese_subtitle` 与 `with_embedded_chinese` 分别表示外挂和内嵌来源，两者可能重叠。

`GET /api/admin/media` 总是快速返回缓存。`index_ready=false` 表示首次索引尚未完成；此时 `refreshing=true`，前端应轮询刷新状态。刷新失败时 `index_ready=true` 的旧快照仍可继续使用，错误保存在 `refresh.error`。

### 媒体浏览诊断

管理页每次点击目录会生成一个 `nav_id`，并通过 `POST /api/admin/media/browser-event` 依次记录 `nav`、`state` 和 `render`。该接口只接受受限字段、最多 12 个异常候选，不接收媒体内容或 Provider 凭据。诊断请求失败不会阻塞正常浏览。

正常日志只有 `MEDIA_BROWSER_NAV/API/STATE/RENDER` 汇总；只有叶子范围已经命中视频但没有生成操作实体，或理论操作行与 DOM 行数不一致时，才记录 `MEDIA_BROWSER_INCONSISTENCY` 与 `MEDIA_BROWSER_UNIT_DROPPED`。复现后可执行：

~~~bash
docker logs subtitlehub --since 10m 2>&1 | grep MEDIA_BROWSER
~~~

## 后台刷新媒体索引

`POST /api/admin/media/refresh?full=0` 返回 HTTP 202，启动后台增量刷新；重复调用不会创建并行任务，而是返回当前任务状态。`GET /api/admin/media/refresh` 返回：

~~~json
{
  "ok": true,
  "data": {
    "running": true,
    "full": false,
    "phase": "metadata",
    "discovered": 1576,
    "processed": 940,
    "added": 2,
    "updated": 3,
    "reused": 935,
    "removed": 1
  }
}
~~~

增量刷新仍会轻量遍历配置目录以发现增删改，但只对签名变化的媒体重新读取 NFO、海报和外挂字幕正文。ffprobe 结果按视频二进制签名独立复用；NFO、字幕或封面变化不会重跑，视频大小或 mtime 变化才会失效。`full=1` 会重读文件级 metadata，但仍可安全复用未变化视频的 ffprobe 与 MovieHash cache。

重叠 MediaRoots 会归一为最小有效扫描集合，同一真实路径只产生一个 MediaItem。扫描完成日志包含 `MEDIA_SCAN_RESULT duration_ms` 与汇总型 `MEDIA_SCAN_PERF`，可核对 ffprobe run/reuse/invalidation；损坏 index 会记录 `MEDIA_INDEX_INVALID action=rebuild` 后自动重建。

## 文件夹选择与本地图片

`GET /api/admin/directories?path=/media/links`

只返回文件夹，不返回普通文件。`/media` 可作为浏览入口，但不能保存为扫描根目录；也不能通过 `..` 或符号链接越出 `/media`/已配置媒体根目录。

`GET /api/admin/media/image?path=/media/links/电影/Arrival%20(2016)/poster.jpg`

只允许读取已配置媒体根目录内、最大 25 MiB 的 JPG/JPEG/PNG/WebP 文件。该接口不接受任意容器文件路径。

## 自动匹配并保存

`POST /api/admin/media/download`

~~~json
{
  "video_path": "/media/movie/Avatar.2009.mkv",
  "force": false
}
~~~

`video_path` 必须是 `/api/admin/media` 返回的绝对路径，并且解析符号链接后仍位于已配置媒体根目录内。

成功响应：

~~~json
{
  "ok": true,
  "data": {
    "video_path": "/media/movie/Avatar.2009.mkv",
    "saved_path": "/media/movie/Avatar.2009.zh-CN.ass",
    "provider": "assrt",
    "score": 94,
    "subtitle_name": "Avatar.2009.zh-CN.ass"
  }
}
~~~

## 保存手动选择结果

先调用 `/api/admin/search`，再把返回的 `file_id` 写入：

`POST /api/admin/media/save`

~~~json
{
  "video_path": "/media/tv/Show/Season 01/Show.S01E03.mkv",
  "file_id": 436921,
  "force": false
}
~~~

保存 API 成功后，Web 管理页会刷新媒体索引，恢复进入手动搜索前的文件夹、视图和分页，并定位刚更新的视频。若原筛选为“缺中文字幕”，页面会切换到“全部”，因为该项目已经不再符合原筛选条件。

## 直接上传本地字幕

`POST /api/admin/media/upload` 使用 `multipart/form-data`：

| 字段 | 说明 |
| --- | --- |
| `video_path` | 必填，媒体索引中的目标视频绝对路径 |
| `scope` | `video` 或 `series` |
| `language` | `zh-CN`、`ze`、`zh-TW` 或 `zh` |
| `force` | 是否覆盖已有同语言、同格式字幕 |
| `files` | 一个或多个上传文件；电影/单集只能选择一个，整部剧最多处理 100 个 |

支持 SRT、ASS、SSA、VTT、SUB、ZIP、RAR、7z。电影压缩包会选出最佳字幕；剧集批量推荐多选普通字幕或 ZIP。ZIP 中字幕按 `SxxExx`、`Exx`、`第 N 集`、动漫 `- N` 等标记映射到同一 `series_key` 下的集数。

~~~json
{
  "ok": true,
  "data": {
    "scope": "series",
    "uploaded": 2,
    "failed": 0,
    "unmatched": 1,
    "outcomes": [
      { "source_name": "Show.S01E01.srt", "video_path": "/media/tv/Show.S01E01.mkv", "saved_path": "/media/tv/Show.S01E01.zh-CN.srt", "status": "uploaded", "message": "已保存到视频旁" },
      { "source_name": "说明.txt", "status": "unmatched", "message": "无法从文件名识别对应集数" }
    ]
  }
}
~~~

单文件最大 32 MiB、整个 HTTP 请求最大 128 MiB。所有目标都经过媒体根目录和真实路径校验，归档解压也有文件数量与总大小限制。

## 手动忽略与恢复

`POST /api/admin/media/ignore`

~~~json
{ "video_path": "/media/tv/Show/Season 01/Show.S01E03.mkv", "ignored": true }
~~~

后端根据媒体类型决定范围：电影只保存该视频路径；电视剧和动漫使用 `series_key`，一次操作整部剧。忽略项目仍可在“已忽略”筛选中恢复，但不会计入 `total_videos`、`missing_chinese` 等有效媒体统计，也不会进入自动扫描。

## 外挂字幕清单与删除

`GET /api/admin/subtitles` 返回当前媒体索引中的外挂字幕。新下载或本地上传会关联 `download_record_id`、Provider 快照、目标视频和匹配分；不能可靠推断评分的旧字幕返回 `score_known: false`。

~~~json
{
  "ok": true,
  "data": {
    "total": 2,
    "managed": 1,
    "low_score": 1,
    "unknown_score": 1,
    "minimum_score": 70,
    "items": [
      {
        "video_path": "/media/movies/Example/Example.mkv",
        "subtitle_path": "/media/movies/Example/Example.zh-CN.srt",
        "source": "download",
        "provider_name": "ASSRT 射手网",
        "score": 42,
        "score_known": true,
        "can_delete": true
      }
    ]
  }
}
~~~

`POST /api/admin/subtitles/delete`：

~~~json
{
  "items": [
    {
      "video_path": "/media/movies/Example/Example.mkv",
      "subtitle_path": "/media/movies/Example/Example.zh-CN.srt"
    }
  ]
}
~~~

单次最多 100 项。服务端不会信任前端路径：每项必须属于当前媒体索引、位于已配置媒体根目录、与指定视频同目录同名、是普通字幕文件且不是符号链接；`.idx`/`.sub` 配对文件会一起处理。删除历史不会抹除，下载记录写入 `deleted_at`，对应影片会重新进入增量刷新和后续匹配范围。

## 目录策略配置

v0.2.24 的状态版本为 12、媒体索引版本为 6、媒体身份版本为 3。媒体目录必须是明确的具体绝对路径，`/` 和 `/media` 会被拒绝：

~~~json
{
  "manual_only_directories": ["/media/纪录片"],
  "auto_download_chinese_movies": false,
  "auto_download_series": false
}
~~~

字幕源支持独立搜索/下载偏好；它们只在身份、MovieHash、分数、Release Fit、Rating 和 DownloadCount 都无法区分候选时作为最终 tie-break。默认来源和自定义来源都可删除：

~~~json
{
  "providers": {
    "subhd": {
      "enabled": true,
      "base_url": "https://subhd.me",
      "mirror_urls": ["https://subhd.one", "https://subhd.top", "https://subhd.cc"],
      "cookie": "",
      "request_interval_seconds": 3,
	  "timeout_seconds": 30,
      "cooldown_seconds": 120
    },
    "removed_providers": [],
    "search_order": ["subhd", "assrt", "opensubtitles"],
    "download_order": ["subhd", "assrt", "opensubtitles"],
    "custom": []
  }
}
~~~

`custom[].type` 可为 `subhd`、`assrt` 或 `opensubtitles`。`custom[].id` 是稳定唯一标识，`custom[].name` 是必填且可修改的 1～40 字符显示名称，两者不能混用。删除默认来源会把稳定 ID 写入 `removed_providers` 并从运行时及两套顺序移除；之后可新增同协议自定义来源。SubHD 是网页型来源，Cookie 可选；若站点要求验证码，Provider 会停止并提示用户通过浏览器处理，不会自动绕过。

搜索结果、文件引用、任务和下载记录都保存 `provider_id/type` 及当时的 `provider_name_snapshot`。Provider 后续改名不会重写旧任务的显示名称。

从旧状态升级时会保留原有配置与记录，旧的 `exclude_chinese_videos` 字段不再使用。

`scanned_videos` 表示本轮真正访问字幕源的新增、变化、到期重试视频数，不是媒体库总数。`matched_subtitles`、`downloaded`、`failed` 同样只表示当前正在执行或最近一次完成的扫描；进程重新启动时清零，不是历史累计统计。自动失败记录按 6 / 12 / 24 小时退避，视频签名或字幕源配置变化会立即允许重试；人工 `POST /api/admin/scan` 忽略等待时间。

## 字幕源状态

`GET /api/admin/overview`、`POST /api/admin/providers/test` 和 `POST /api/admin/providers/{id}/test` 返回的每个字幕源包含：

~~~json
{
  "id": "opensubtitles",
  "state": "unavailable",
  "healthy": false,
  "configured": true,
  "download_configured": true,
  "message": "下载服务暂时不可用，搜索仍可用",
  "search_healthy": true,
  "search_message": "搜索接口正常",
  "download_healthy": false,
  "download_verified": true,
  "download_message": "OpenSubtitles 字幕文件获取接口暂时不可用（HTTP 503）；已暂停约 2 分钟",
  "auth_healthy": true,
  "auth_verified": true,
  "auth_message": "账号鉴权正常",
  "link_healthy": true,
  "link_verified": true,
  "link_message": "下载链接生成正常",
  "file_healthy": false,
  "file_verified": true,
  "file_message": "OpenSubtitles 字幕文件获取接口暂时不可用（HTTP 503）",
  "checked_at": "2026-08-10T12:03:26+08:00",
  "last_success_at": "2026-08-10T11:58:02+08:00",
  "last_failure_at": "2026-08-10T12:03:26+08:00",
  "failure_since": "2026-08-10T12:03:26+08:00",
  "retry_at": "2026-08-10T12:05:26+08:00",
  "consecutive_failures": 1
}
~~~

`state` 可能是 `healthy`、`degraded`、`unavailable`、`unchecked`、`unconfigured` 或 `disabled`。OpenSubtitles 主动检测会验证搜索接口、登录和 Bearer Token，但不会为了健康检查消耗一次字幕下载额度，因此下载链接和字幕文件在首次真实下载前显示“待验证”。真实下载结果优先级更高，连接检测不会清除已经观测到的 503/429 状态。

四段状态含义：

| 字段 | 对应链路 |
| --- | --- |
| `search_*` | `GET /subtitles` |
| `auth_*` | `POST /login` 与 `GET /infos/user` |
| `link_*` | `POST /download` 生成临时链接 |
| `file_*` | 请求临时链接并获取实际字幕文件 |

不需要账号或下载链接的 Provider 会在对应阶段返回“不适用”，不作为故障处理。

`last_success_at`、`last_failure_at`、`failure_since`、`retry_at` 和 `consecutive_failures` 是当前进程内的运行时观测值，不写入 SQLite。`retry_at` 只在 circuit 仍处于 active cooldown 时存在；cooldown 自然到期只清除此字段，不代表 Provider 已恢复。只有真实 Search、Download 或手动检测成功才会结束连续故障周期并清除 `failure_since` 与 `consecutive_failures`。历史最近失败时间仍保留到进程结束。手动检测不受旧 circuit 阻挡，会真实访问上游并立即更新这些字段。

## 任务统计口径

`GET /api/admin/tasks?status=failed&scope=latest-scan` 使用与概览“本次处理失败”相同的最近扫描 ID。概览数字表示受影响视频数；任务页同时显示任务记录条数，并在历史合并记录上用 `occurrences`/`targets` 解释一个记录影响的多个视频。

任务类型与状态是稳定枚举：

| `type` | 页面标签 |
| --- | --- |
| `scan` | 字幕扫描 |
| `download` | 自动字幕下载 |
| `media-download` | 手动字幕下载 |
| `upload` | 本地字幕上传 |

状态包括 `running`、`success`、`partial`、`failed`。批量上传只要同时存在成功项和失败/未匹配项，就返回 `partial`，不会误标为全部成功。

新任务可带结构化 `summary`；旧任务继续保留 `message`，无需迁移：

~~~json
{
  "id": "task-id",
  "type": "scan",
  "status": "success",
  "message": "扫描完成",
  "targets": ["/media/links/电影", "/media/links/电视剧"],
  "summary": {
    "indexed": 1566,
    "processed": 3,
    "manual_only": 1458,
    "external_chinese": 93,
    "embedded_chinese": 14,
    "missing": 1,
    "deferred": 1,
    "ignored": 0,
    "matched": 1,
    "downloaded": 1,
    "failed": 0
  }
}
~~~

管理 API 中语义为必需集合的字段在为空时固定输出 `[]`，包括媒体、任务、下载、Provider 状态/顺序、字幕、目录项和评分依据；可选集合可以省略。Web 客户端仍会在 API 边界归一化旧版 `null` 响应。

## 上游错误

OpenSubtitles 返回 HTML 错误页时，服务不会把页面源码写入 API 或任务记录。API Key 足以参与手动搜索；自动下载要求 API Key、用户名和密码齐全。常见错误会归一化为中文，例如：

~~~text
OpenSubtitles 字幕文件获取接口暂时不可用（HTTP 503）
~~~

OpenSubtitles 的 TLS 连接由 Go 标准 Transport 自动协商 HTTP/2/HTTP/1.1。若仍收到 HTTP/2 帧被 HTTP/1.x parser 读取一类的底层错误，API 只返回 `OpenSubtitles HTTP 协议协商异常`，原始二进制错误仅写入服务日志。

`POST /download` 的 502/503/504 会按 1、3、8 秒退避重试；临时字幕文件地址故障则只重试同一个 URL，不会重复申请下载链接或额外占用下载次数。重试仍失败后约 90 秒熔断；429 使用上游 `Retry-After`。自动下载会继续尝试其他来源，来源级故障后可接受比正常阈值最多低 10 分且不低于 55 分的降级候选。仅下载链路熔断时仍可手动搜索；搜索链路本身限频或临时故障时，搜索也会暂停到熔断期结束。

ASSRT 的 `/v1/sub/search`、`/v1/sub/detail` 和 `/v1/user/quota` 共用同一个客户端限速器：相邻 API 请求至少间隔 3.2 秒，约 19 次/分钟。若上游仍返回 HTTP 509、状态码 30900、429 或临时 5xx，SubtitleHub 会暂停该来源，并在自动任务中降级到下一个已启用来源。

ASSRT 的 `sub.subs` 同时接受数组和单个对象。SubHD 的网页请求固定单并发并按配置间隔节流；主地址失败会依次尝试备用地址，HTTP 429、临时 5xx 或验证码会触发冷却并降级到下一字幕源。
