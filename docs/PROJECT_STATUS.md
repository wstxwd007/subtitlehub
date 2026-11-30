# SubtitleHub 项目状态

> 状态基线：`main` 最新提交 `1a37d5cb19c0561f8944649ec53b019e0091c830`（2026-11-29 UTC）。本文件记录本次治理审计可从仓库内容确认的事实；未实际运行的测试不标记为通过。

## 当前版本与交付形态

- 应用版本：**v0.2.24**（README、前端 package metadata 与 Dockerfile 默认 APP_VERSION 一致）。
- 产品：面向 NAS 的自托管字幕聚合、匹配、下载与本地字幕管理服务。
- 镜像：`wstxwd007/subtitlehub`，多架构 `linux/amd64`、`linux/arm64`。
- 持久化：SQLite（WAL）与独立媒体索引快照；容器升级通常保留 `/data`。
- 发布：GitHub Actions 的 Docker Hub 工作流；版本标签触发正式版本构建，只有符合工作流条件的正式版本/主分支事件才生成 `latest`。详细行为以工作流为准。

## 技术架构

| 层 | 技术/职责 |
| --- | --- |
| Web UI | Svelte 5、TypeScript、Vite 8；桌面与移动端管理界面 |
| API/服务 | Go；同源 HTTP 管理 API、健康检查、静态资源嵌入 |
| 数据 | SQLite WAL；版本化 JSON 状态；媒体索引独立缓存 |
| 字幕来源 | SubHD Web、ASSRT、OpenSubtitles；Provider 故障隔离 |
| 媒体处理 | 本地媒体扫描、NFO/图片读取、ffprobe、MovieHash、归档解包、编码转换、字幕时间轴粗校验 |
| 容器 | Alpine runtime；Go CGO/SQLite；BuildKit 多阶段构建 |
| 验证 | `make verify`；Dockerfile 内另有前端、Go test/vet 门禁 |

主要代码边界：`cmd/subtitlehub`、`internal/server`、`internal/app`、`internal/providers`、`internal/matcher`、`internal/subtitle`、`internal/store`、`internal/webui`、`web`。架构细节见 [ARCHITECTURE.md](ARCHITECTURE.md)，接口见 [API.md](API.md)。

## 已完成能力（按当前文档/代码基线描述）

- 多 Provider 搜索与故障隔离，分别管理搜索/下载能力状态、限流和熔断。
- 分层身份匹配、片源适配、质量排序与自动下载资格控制；未知证据保持未知。
- 媒体目录索引、增量刷新、缓存复用、媒体忽略、NFO 元数据和本地 artwork 读取。
- 外挂字幕发现、内嵌字幕轨检测（可选）、字幕上传/保存/删除和安全路径校验。
- 字幕归档处理、常见编码转换、大小/条目/时间限制及写入前校验。
- BDMV 逻辑电影识别、MPLS 主播放列表确认、片段证据与保守 MovieHash 策略。
- 响应式管理 UI、任务/下载历史、诊断日志与健康检查。
- Docker Hub 双架构发布工作流，包含 OCI 元数据、manifest/版本验证及容器 smoke test（实际执行仍以每次 Actions 记录为准）。

## 版本化状态与兼容性

当前架构文档记录：SQLite StateVersion=12、media-index version=6、media identity version=3。升级/回滚应遵循专题文档，不应手工删除 `/data`。本文件不替代具体版本的迁移说明。

## 遗留风险与限制

1. **管理面认证**：管理页面/API 默认不提供登录认证，面向可信家庭局域网；不得直接暴露公网。远程访问应置于具备身份认证与 HTTPS 的受控反向代理之后。
2. **上游依赖**：字幕站点可能限流、变更页面结构、要求鉴权或临时不可用；Provider 冷却/降级不能保证上游持续可用。
3. **匹配正确性**：自动匹配仍可能遇到元数据缺失、同名版本、发行版差异和字幕质量问题；身份等级与时间轴粗校验是风险控制，不是正确性保证。
4. **内嵌字幕可见性**：ffprobe 可识别可选择轨道；烧录字幕不做 OCR，图像字幕也不保证可编辑或准确识别语言。
5. **媒体库规模/资源**：大规模 NAS 扫描仍受 CPU、磁盘 I/O、ffprobe 与媒体挂载稳定性影响；应关注诊断日志与扫描耗时。
6. **供应链与发布凭据**：Docker Hub 发布依赖 GitHub Actions Secrets 和上游 Actions；需定期审查凭据权限、第三方 Action 版本与发布记录。
7. **测试状态**：本次 Phase 1 为文档治理，没有执行完整 `make verify` 或镜像构建；本 PR 的 CI 状态应以 GitHub Actions 实际结果为准。

## Phase 1 合并记录

- PR #16 已于 2026-11-30 合并。
- Merge commit SHA：`04b56d6a154c612eca2dc7f03146e598b4ffe47d`。
- 合并前修订 HEAD 的 CI Run #80 已成功；Run head SHA：`75c864e5e43e2fc44f79c2e0b8c31e29dd6b37a3`。
- 合并仅包含五个 Markdown 文件；未修改业务源码、应用版本、Docker 构建/发布工作流、仓库设置或生产环境。

## 验收状态（Phase 1）

- [x] 版本、架构和主要能力根据 main 文档核对。
- [x] 管理 API、媒体文件边界、Provider 与 Docker Hub 发布风险已记录。
- [x] 后续路线图已建立。
- [ ] 本机完整 `make verify`：本轮未执行；GitHub Actions Run #51 已执行前端 check/test/build、Go test、Go Race Test 和 Go vet。`make verify` 本身不包含 Race Test。
- [x] GitHub Actions：Phase 1 审核基准 commit `a712569e2bb1c2b5190258e2b7e4b7b19dae754d` 的 CI Run #51 已完成并成功；该 Run 精确匹配当时 PR HEAD。后续文档修订的最新 HEAD CI 必须在合并前另行确认。
- [ ] PR 审阅与合并：文档修订已完成，等待最新 PR HEAD CI 与合并前状态复核。

## 资料索引

- [项目 README](../README.md)
- [架构说明](ARCHITECTURE.md)
- [API 规范](API.md)
- [Docker Hub 发布](DOCKER_HUB.md)
- [BDMV 专题](BDMV.md)
