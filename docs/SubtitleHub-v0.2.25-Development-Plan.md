# SubtitleHub v0.2.25 安全与稳定性开发方案

> 本文是设计评审稿与开发准备基线，不是业务实现完成声明，也不授权合并本 PR、发布正式版本、覆盖 `latest`、修改仓库设置或操作生产 QNAP。设计批准前，仅允许测试契约、文档和不依赖未决设计的准备工作。

## 1. 基线与决策摘要

- 当前应用基线：v0.2.24；技术架构保持 Go + Svelte + SQLite。
- Phase 1 PR #16 已合并，merge commit：`04b56d6a154c612eca2dc7f03146e598b4ffe47d`。
- Phase 1 合并后的 main 开发基线：`9e48cef41d752a157bbf618ffd138d47c980421f`。
- 本设计分支已将 Phase 1 main 纳入历史；PR #17 仍为设计审核 PR，不合并。
- 原设计文档中的完整 PR #16 diff 和重复审计叙述已移除，改为引用 GitHub 原始 PR/Actions 证据。
- Phase 1 Run #51 对应原审核 commit；修订 PR #16 HEAD 的 Run #80 完成成功，head SHA 精确匹配 `75c864e5e43e2fc44f79c2e0b8c31e29dd6b37a3`。
- PR #17 的 Run #52：completed / success，head SHA `50e109a68aa08228faa679d436f56a331c5792b8`。这是同步 main 和本次设计稿修订之前的旧 HEAD 证据；本次更新后应以最新 PR HEAD 的 CI 为准。

### 核心设计原则

1. 管理 API 默认拒绝访问；仅健康检查、认证状态、一次性初始化和登录等明确列入 allowlist 的路由公开。
2. 不以“第一个访问页面的 LAN 用户”创建管理员。首次初始化必须持有宿主机侧一次性 bootstrap secret。
3. 所有 HTTP 路由显式声明访问策略；不能仅保护 `/api/admin/*` 或依赖 URL 前缀猜测敏感性。
4. Provider secret 在 API 中只显示是否已配置；绝不回传原值或以掩码值冒充真实值。
5. 凭据加密必须同时定义密钥生命周期、备份恢复和旧版本回滚；密钥丢失时 fail closed，不静默清空或重建密钥。
6. SQLite 继续使用 WAL；运行中备份必须使用 SQLite Online Backup API 或等价一致性机制。
7. 先保证升级/恢复，再做不可逆数据转换；v0.2.24 用户不得被要求删除 `/data` 或重配所有 Provider。
8. 所有既有匹配体系、媒体索引、BDMV、Docker Hub 多架构与供应链证明保持不变。

## 2. 已确认的 v0.2.24 风险

- 管理 UI/API 没有内建认证；路由中包含配置、媒体信息、任务、下载、上传、删除和状态修改等敏感操作。
- `GET /api/admin/config` 与配置更新响应可能序列化 Provider API Key、Token、Cookie、Password。
- Provider 凭据存于 SQLite JSON state，当前没有应用层加密；DB、WAL 和备份均应视为敏感数据。
- Provider 日志、任务错误、API 错误的全局脱敏尚未证明完整。
- SubHD Cookie、ASSRT Token、OpenSubtitles API Key/Password、自定义 Provider 的 Cookie/Token/API Key/Password 更新语义不完全一致；空值保留、替换和清除需要统一。
- StateVersion 当前为 12；Store 使用 SQLite WAL；直接复制正在写入的主 DB 文件不能保证备份完整。
- 当前没有本地管理员初始化、会话、CSRF/Origin/Host 和可信代理边界。
- Dependabot、govulncheck、npm audit、容器镜像漏洞扫描尚未形成完整门禁。Rulesets 查询结果不代表经典分支保护状态；仓库设置仍需维护者单独授权后修改。

## 3. v0.2.25 目标架构与设计

### 3.1 单管理员认证与生命周期

- 单管理员、本地账号；不引入多用户、RBAC、OAuth、LDAP、Redis 或独立数据库。
- 密码使用 Argon2id，存储 hash、salt 和参数，不存明文；参数需在 QNAP ARM64/AMD64 目标设备测量登录耗时和内存占用。
- Session 使用高熵随机 opaque token；数据库仅保存 token hash、创建时间、idle/absolute expiry、撤销状态和必要的安全元数据。
- Cookie：HttpOnly、SameSite=Lax（若交互验证允许则评估 Strict）、Path=/、无 Domain；HTTPS 时 Secure=true。密码、session、CSRF token 不写入 localStorage。
- 登录、注销、会话过期、空闲超时、绝对超时、密码修改和管理员恢复均有明确行为。密码修改及恢复成功后撤销所有旧 session。
- 登录失败使用 per-client + global 限速、指数退避和有界状态；来源地址只取 RemoteAddr，只有显式可信代理 CIDR 才解析转发头。不得信任任意 X-Forwarded-For。
- HTTP LAN 兼容：管理员完成初始化后，允许受信任局域网内同源 HTTP 管理，但 UI 必须持续提示传输不加密；对非私有/非本地客户端不提供明文 HTTP 登录通道。首次 bootstrap 必须经 HTTPS 或宿主机本机 CLI/exec 完成，不允许通过明文 HTTP 发送可抢占的一次性初始化 token。HTTPS 可由应用直连 TLS 或明确配置的可信反向代理终止。
- 代理的 Host、Proto、Client IP 仅在 RemoteAddr 命中配置的 trusted proxy CIDR 后读取。不得从不可信 forwarded header 推断 HTTPS。

### 3.2 首次安全初始化与恢复

- 新安装和 v0.2.24 升级均进入 `setup_pending`；未完成初始化时所有管理 API 默认拒绝，不能开放匿名管理能力。
- 初始化需要一次性 bootstrap token；禁止仅凭 LAN 可达、首个请求或浏览器首次访问抢占管理员。
- 推荐启动时在持久化 `/data` 下生成随机 token 文件，目录/文件权限最小化（目录 0700、文件 0600），owner 与容器 PUID/PGID 一致；管理员通过 NAS 本机管理权限执行 `docker exec` 读取，再在初始化页提交。不得把 token 写入日志、健康检查、普通 API、容器环境 dump 或前端存储。
- Token 仅可成功使用一次；初始化事务提交成功后立即作废。生成失败或权限不安全时服务保持 setup-pending，不回退到匿名模式。
- 密码遗失恢复仅允许宿主机控制路径（本地 CLI / docker exec 生成一次性 recovery token）；不提供无认证 HTTP 重置后门。恢复成功强制设置新密码并撤销所有 session。
- 容器重启/重建只要保留 `/data` 就保留管理员状态；容器镜像层不可作为唯一认证状态存储。丢失持久化数据时按备份恢复流程，不自动创建默认管理员。

### 3.3 全量 HTTP 路由盘点与授权

开发前生成并纳入 PR 的路由清单，逐项记录 HTTP method、path、handler、是否读取敏感状态、是否产生副作用、权限策略和测试用例。盘点来源必须是当前 `internal/server` 的全部注册点，而不是只搜索 `/api/admin/`。

#### 当前 main 路由盘点（基线 `9e48cef41d752a157bbf618ffd138d47c980421f`）

以下清单直接按 `internal/server/server.go: New` 的 ServeMux 注册点整理。当前版本**没有任何内建认证或授权中间件**；表中“目标策略”是 v0.2.25 设计目标，不代表现状已受保护。

| Method | Path | Handler / 作用 | 敏感性与副作用 | v0.2.25 目标策略 |
| --- | --- | --- | --- | --- |
| GET | `/healthz` | `health` | 公开探活；当前还返回 version、web bundle、时间 | 公开最小存活状态；删除不必要元数据 |
| GET | `/api/admin/overview` | `adminOverview` | Provider 状态、任务摘要和服务信息 | 管理员 session |
| GET | `/api/admin/config` | `adminConfig` | 配置、媒体根目录、Provider 配置状态 | 管理员 session |
| PUT | `/api/admin/config` | `adminUpdateConfig` | 修改设置与 Provider 凭据 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/search` | `adminSearch` | 使用 Provider 配置访问上游 | 管理员 session + CSRF/Origin |
| GET | `/api/admin/media` | `adminMedia` | 返回本地媒体路径和元数据 | 管理员 session |
| POST | `/api/admin/media/refresh` | `adminMediaRefresh` | 启动/排队媒体索引刷新 | 管理员 session + CSRF/Origin |
| GET | `/api/admin/media/refresh` | `adminMediaRefreshStatus` | 返回扫描进度与错误状态 | 管理员 session |
| GET | `/api/admin/media/image` | `adminMediaImage` | 读取配置媒体根目录中的图片 | 管理员 session |
| GET | `/api/admin/directories` | `adminDirectories` | 浏览允许范围内的目录结构 | 管理员 session |
| POST | `/api/admin/media/download` | `adminMediaDownload` | 下载并写入字幕文件 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/media/bluray/select-playlist` | `adminBluraySelectPlaylist` | 修改 BDMV 选择状态 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/media/save` | `adminMediaSave` | 保存字幕到媒体目录 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/media/upload` | `adminMediaUpload` | 上传、解析并写入字幕文件 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/media/ignore` | `adminMediaIgnore` | 修改媒体忽略状态 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/media/browser-event` | `adminMediaBrowserEvent` | 写入受限浏览诊断事件 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/ui/render-error` | `adminUIRenderError` | 写入前端错误诊断 | 管理员 session + CSRF/Origin |
| GET | `/api/admin/subtitles` | `adminSubtitles` | 返回媒体字幕清单和路径 | 管理员 session |
| POST | `/api/admin/subtitles/delete` | `adminSubtitleDelete` | 删除媒体字幕文件 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/download` | `adminDownload` | 启动下载任务 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/scan` | `adminScan` | 启动扫描任务 | 管理员 session + CSRF/Origin |
| GET | `/api/admin/tasks` | `adminTasks` | 返回任务历史和诊断信息 | 管理员 session |
| GET | `/api/admin/downloads` | `adminDownloads` | 返回下载历史与本地保存路径 | 管理员 session |
| POST | `/api/admin/providers/test` | `adminProviderTest` | 访问配置的 Provider 上游 | 管理员 session + CSRF/Origin |
| POST | `/api/admin/providers/{id}/test` | `adminProviderTestOne` | 访问指定 Provider 上游 | 管理员 session + CSRF/Origin |
| 任意（当前） | `/` | `static` SPA 静态资源兜底 | 不读取业务状态；当前 pattern 未限定 method，handler 也未限制非 GET/HEAD 请求 | 公开 GET/HEAD；其他 method 返回 405 |

**必须在 PR-A/PR-B 覆盖的当前缺口：**

- 所有 `/api/admin/*` 当前均可匿名访问；不能只保护 `/api/admin/` 前缀中的部分路由。
- `/healthz` 当前返回版本、bundle ID 和时间；上线认证后应收敛为最小探活字段，避免将服务元数据作为匿名接口长期暴露。
- SPA `/` catch-all 当前没有 method 限制；独立的小型安全修复可先限制 GET/HEAD，避免 POST/PUT 等请求被静态 HTML 响应吞掉。
- Go 1.22+ ServeMux 的 method-aware pattern 负责上述显式 API method 匹配；新增 route 必须进入这份清单，自动测试应从注册表枚举，未声明 policy 的 route 默认 deny。

| 路由类别 | 访问策略 |
| --- | --- |
| 最小健康检查（例如现有 healthz 路由） | 公开；只返回存活/就绪，不暴露配置、路径、Provider 状态或内部错误 |
| 认证状态查询 | 公开；只返回 setup-required / authenticated 等最小状态 |
| 首次 bootstrap | 公开路由但必须验证一次性 bootstrap token、Host/Origin、限速 |
| Login | 公开路由但必须验证 Origin/Host、限速；不泄露账号/密码存在性 |
| Logout / password change / recovery | 必须有有效 session；recovery 使用宿主机一次性 token 的受限流程 |
| 所有其他 API、下载、上传、删除、任务、配置、媒体索引、Provider 状态和状态修改 | 默认要求管理员 session；逐项列出，不得因路由不在 `/api/admin/` 而豁免 |
| 静态 UI、JS、CSS、图标 | 可公开加载 UI 外壳；UI 数据/API 仍受认证保护，不内嵌任何 secret |

实现使用路由注册时的显式 policy 或集中路由表；未知/新增路由默认 deny。测试从注册路由表自动枚举，确保每个敏感 GET/POST/PUT/PATCH/DELETE 都有匿名拒绝、已认证允许和必要 CSRF 用例。不得只靠前端隐藏控件。

### 3.4 CSRF、Origin、Host 与请求来源

- 对所有有副作用请求验证 Origin 与 Host；无 Origin 的非浏览器客户端按明确策略处理，不允许模糊放行。
- 使用 session-bound CSRF token，通过自定义请求头提交；与 SameSite Cookie、Fetch Metadata 联合防护。
- Login/bootstrap 也执行来源校验，防止跨站初始化/登录 CSRF。
- 默认不启用跨域 credential；不设置通配 CORS。确需跨域时必须是精确 allowlist 与明确 preflight。
- Host allowlist 支持 NAS IP/域名及受信代理部署；拒绝异常 Host、DNS rebinding 形式的 Host 注入。
- forwarded headers 只有来自显式可信代理的请求才解析；不可信来源一律忽略并使用 socket peer 信息。
- 公开健康检查只提供最小状态，不返回版本敏感信息、媒体路径、配置或诊断堆栈。

### 3.5 Provider 凭据 API 与脱敏

所有 Provider 采用一致的 secret patch 语义：

- omitted / unchanged：保留数据库中的现有凭据；
- set：用新凭据替换；
- clear：显式清除；
- API GET 与 PUT response：只返回 `secret_present` / `configured` 布尔状态，绝不返回明文、密文或固定掩码。
- 前端可显示“已配置”，用户未操作 secret 字段时不提交该字段；替换和清除必须是明确动作。
- 掩码字符串只作为 UI 占位展示，不得被后端当作新凭据保存；测试覆盖常见星号/圆点掩码与旧版前端 payload。
- 一致覆盖 SubHD Cookie、ASSRT Token、OpenSubtitles API Key/Password、所有自定义 Provider 的 Cookie/Token/API Key/Password。
- Provider 创建、更新、删除、导入、旧配置加载和错误恢复路径都使用同一套 secret codec 和 patch 规则。
- 日志/错误统一使用 allowlist 字段；禁止记录完整 headers/body、Authorization、Cookie、密码、API Key、签名下载 URL。对 Provider error、任务记录、诊断导出和 API error 使用 canary secret 测试。

### 3.6 凭据加密与密钥管理（设计批准前禁止实现）

推荐 envelope encryption：AES-256-GCM；每个 secret 使用随机 nonce，AAD 绑定 provider ID、字段名和 envelope version/key ID。密文结构带 version、key ID、nonce、ciphertext；不把 master key 放入 SQLite。

**密钥来源和持久化：**

1. 优先支持管理员显式注入 `SUBTITLEHUB_CREDENTIALS_KEY`（32-byte key 的规范编码），适用于外部 secret 管理。
2. 若未注入，首次启用凭据加密时生成独立随机 key file，建议路径 `/data/keys/provider-secrets.key`；目录 0700、文件 0600、owner 与容器 PUID/PGID 一致。
3. key file 放在持久化卷以支持容器重建；镜像升级/容器重建不得重新生成或覆盖现有 key。检测到密文已存在但 key 缺失时必须 fail closed，绝不自动生成新 key。
4. 同卷 key file 只能防止“单独数据库副本”泄露，不能防止整个 /data 卷同时泄露。部署文档必须说明此边界。

**密钥生命周期与恢复：**

- 容器重建：持久化 `/data` 或重新注入相同外部 key 后应可解密；测试容器替换、权限变化和 PUID/PGID。
- 备份：SQLite 一致性备份与 key file 必须作为一个恢复集，但 key 应被单独加密/受控保管；不得把明文 key 上传为普通 artifact。
- 恢复：先恢复 key，再恢复数据库；校验 key ID 与 AEAD tag 后才启动 Provider。缺 key 或解密失败时服务启动为受限恢复状态，保留密文，不清空凭据。
- 密钥丢失：无法恢复的旧密文不可逆；允许管理员通过认证后的 UI 逐项重新输入凭据，绝不伪造解密成功。
- 轮换：支持 old key decrypt + new key encrypt 的事务式重加密；所有 secret 校验成功后原子提交新 envelope 和 active key ID。中途失败保持旧密文和旧 key 可用。
- 旧数据迁移：先完成并验证 v0.2.24 明文备份；加密迁移必须可重试、可回滚。不得在迁移成功前删除原始备份。
- 明文清理：迁移后执行 WAL checkpoint/truncate，并按 SQLite 支持的安全流程处理旧页；记录数据库、WAL、临时文件和旧备份的清理边界。必须明确 SSD/NAS snapshot、快照历史和闪存磨损均可能使“物理不可恢复擦除”无法保证。
- 旧版本回滚：v0.2.24 不认识新认证状态和密文格式，禁止直接用旧二进制打开升级后的 DB。回滚必须停容器、隔离网络、恢复升级前完整 DB/WAL 备份及对应明文状态，再启动旧镜像。新旧数据分开保存。

### 3.7 SQLite、StateVersion 与备份恢复

- 保留 SQLite WAL 与当前 Store 架构，不引入新数据库。
- StateVersion 从 12 增量迁移到 13（若实现需要拆分版本，需逐版说明）；使用显式 version switch，未知未来版本拒绝启动，迁移幂等且每一步可测试。
- 迁移前创建一致性备份；使用 SQLite Online Backup API 或等价锁定/一致性机制，不能只复制正在写入的主 DB 文件，也不能漏掉 WAL 中已提交事务。
- 备份包含源 StateVersion、目标版本、时间、校验和、应用版本及 key ID；备份文件权限最小化。恢复前校验完整性、schema、状态版本和密钥可用性。
- 迁移失败不得覆盖唯一原件；保留旧 DB 和 WAL，恢复到可启动状态并输出脱敏诊断。
- Store 独立测试覆盖并发 Save/Load、WAL 恢复、磁盘/写入失败、损坏数据、备份校验、恢复失败、重复迁移和未知未来版本。
- 旧 v0.2.24 fixture 升级后必须保留 Provider、媒体设置、任务/下载记录、媒体索引、Identity、Release Fit、Grade、Quality 与 BDMV 数据；不得要求删除 /data 或重配所有 Provider。

### 3.8 供应链与 GitHub Actions

- Dependabot：gomod、npm、Docker、GitHub Actions 周期更新，合理分组和 PR 数量限制。
- Go：增加 govulncheck；npm：增加 lockfile 审计（如 npm audit）；容器：对最终 amd64/arm64 candidate digest 扫描。
- 分类报告：已确认可利用漏洞、不可达代码路径风险、扫描误报、无修复版本/暂时无缓解方案；每个例外记录依据、责任人/复查条件，不允许无理由忽略，也不盲目升级。
- Actions 使用最小权限；第三方 Action 版本固定到完整 SHA 并有版本注释；Docker build input、基础镜像 digest、构建参数、源 commit 和 provenance 关联可追溯。
- 保留现有 Go Race、Go Vet、前端测试/构建、Dockerfile 测试、双架构构建、镜像元数据校验、SBOM、Provenance 和 Smoke Test。
- Candidate 镜像使用不可变 SHA/tag；扫描与 smoke test 通过后才可由维护者批准晋升。此开发阶段不得发布正式 tag、不得覆盖 `latest`。
- 当前 GitHub branch API 对 main 返回 `protected=false`，且 required status checks 未启用；本次未修改该设置。main branch protection / repository Settings 的实际修改需要单独授权；本设计只提出建议。

## 4. 测试契约与候选版本验收

### 4.1 认证与 API

1. 未认证不能读取任何敏感 API，包括 Provider、媒体路径、任务、下载历史和配置。
2. 未认证不能修改配置、触发扫描/下载、上传字幕、删除字幕或调用其他副作用接口。
3. 所有路由都有 method/path/handler/access policy 清单；新路由默认 deny。
4. CSRF、恶意 Origin、Host injection、DNS rebinding、伪造 forwarded headers 均被拒绝或按明确可信代理策略处理。
5. 登录、注销、会话过期、idle/absolute expiry、密码修改、恢复、旧 session 失效正确。
6. 登录失败限速在单 IP、多 IP、代理伪造和重启场景有效且有界。
7. bootstrap token 不可重用；任意 LAN 客户端不能抢先创建管理员。
8. HTTPS 与可信 LAN HTTP 的 Cookie/Secure、来源校验和 UI 安全提示正确。

### 4.2 Provider 与密钥

9. 配置读取和写入响应不含 API Key、Token、Cookie、Password 明文或密文。
10. secret omitted/unchanged/set/clear 语义对 SubHD、ASSRT、OpenSubtitles 和自定义 Provider 一致。
11. 掩码字符串永不覆盖真实凭据；旧配置和旧前端 payload 不导致意外清除。
12. 日志、任务错误、诊断导出、API 错误和 CI 输出均不包含 canary secret。
13. AES-GCM 正常解密、AAD 绑定、密文篡改、错误 key、key 缺失、轮换失败和 key 恢复测试通过；不可恢复情况 fail closed。

### 4.3 SQLite 与兼容性

14. StateVersion 12 → 新版本迁移保留所有既有业务数据。
15. Store 独立测试覆盖并发读写、WAL checkpoint/恢复、损坏 DB、迁移中断、磁盘满和备份恢复。
16. 备份来自运行中 WAL 数据库时可恢复到一致状态；不能用单文件复制冒充完整备份。
17. 迁移失败保护唯一原件；旧版本回滚必须恢复迁移前备份并验证可启动。
18. 容器重启/重建后认证状态、key、Provider 解密和 session 策略符合设计。

### 4.4 业务回归、供应链与镜像

19. Identity、Release Fit、Grade、Quality、BDMV 逻辑电影识别、媒体索引和并发刷新回归全部通过。
20. Go test、Go Race、Go Vet、前端 check/test/build 全部通过。
21. govulncheck、npm audit、Dependabot 配置和容器扫描可运行；漏洞分类与例外记录齐全。
22. AMD64、ARM64 Candidate 镜像构建、元数据、manifest、SBOM、Provenance 和 Smoke Test 通过。
23. 凭据不得泄露到 API、日志、CI、artifact、公开仓库或镜像层。
24. QNAP 实机完成 fresh install、v0.2.24 升级、重启、备份恢复、密钥恢复和回滚演练后，方可考虑正式发布。

## 5. 开发拆分与顺序

- **准备阶段（设计批准前）**：路由盘点、测试契约、v0.2.24 脱敏 fixture、迁移样本、SQLite backup spike、CI 存储成本评估；不实现认证默认行为、加密 key 管理或不可逆迁移。
- **PR-A：认证基础**：setup-pending、bootstrap、login/logout、session、密码变更/恢复、统一路由授权与前端登录 gate。
- **PR-B：请求来源防护**：CSRF、Origin/Host、trusted proxy、HTTP/HTTPS 策略、登录限速。
- **PR-C：Provider secrets**：统一 DTO 与 patch 语义、redaction、加密 envelope、key lifecycle、v12 migration；须先批准密钥设计和恢复协议。
- **PR-D：SQLite 可靠性**：Online Backup、restore validation、Store concurrency/WAL tests、migration rollback。
- **PR-E：供应链门禁**：Dependabot、govulncheck、npm audit、container scan、Action pinning；不修改仓库 Settings。
- **PR-F：候选镜像与 QNAP 文档**：不可变 Candidate、多架构验收、升级/恢复/回滚手册；不发布正式 v0.2.25。

每个 PR 独立可审查、可回滚；按模块连续开发，优先 GitHub Actions 确定性测试。避免为状态文档重复提交；Actions 额度不足时在安全 Commit 边界暂停并更新简洁状态记录。

## 6. 必须保留与明确排除

必须保留：Go + Svelte + SQLite；Identity / Release Fit / Grade / Quality；BDMV 逻辑电影识别；现有媒体索引与并发刷新；Docker Hub 发布体系；AMD64 / ARM64；SBOM / Provenance；Go Race / Vet；前端测试与构建；镜像元数据验证；发布后容器 Smoke Test；GitHub Actions 存储治理。

本轮不开发：GHCR、PGS OCR、完整 ISO 内部解析、简繁体转换或其他无关功能。不重构匹配体系，不清空 /data，不要求重新配置所有 Provider。

## 7. 授权边界与交付

允许：在独立分支编写测试契约、准备 fixture、执行不依赖未决设计的准备工作，并按已批准设计分模块实现。

必须等待设计批准：认证默认行为、bootstrap/recovery 具体流程、凭据加密主密钥管理、明文凭据迁移/清理、数据库不可逆迁移。

未经批准不得：合并业务开发 PR、创建正式 Release、发布正式镜像、覆盖 Docker Hub `latest`、修改 GitHub 仓库 Settings/branch protection、部署或修改生产 QNAP。

最终交付包括：开发 PR、实际 Commit SHA、完整变更与测试证据、安全扫描结果、Candidate 镜像构建/验证方案、QNAP 升级/验收/回滚说明，以及所有未完成/无法验证事项。应用版本暂不正式发布为 v0.2.25。

## 8. 原始 GitHub 证据

- [PR #16 — Phase 1 governance](https://github.com/wstxwd007/subtitlehub/pull/16)
- [PR #17 — v0.2.25 design review](https://github.com/wstxwd007/subtitlehub/pull/17)
- [PR #16 Run #80 — corrected final PR HEAD](https://github.com/wstxwd007/subtitlehub/actions/runs/46420218346)
- [PR #17 Run #52 — previous design-document revision](https://github.com/wstxwd007/subtitlehub/actions/runs/46328182275)
- [Phase 1 merge commit](https://github.com/wstxwd007/subtitlehub/commit/04b56d6a154c612eca2dc7f03146e598b4ffe47d)
