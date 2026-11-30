# SubtitleHub v0.2.25 Development Plan

> 本文件是终审与开发准备文件，不是开发授权或发布授权。审计基于 GitHub 当前可读取的 `main` 和 PR #16；未修改业务源码、仓库设置或生产环境。PR #16 未合并。

## 0. 决策摘要

- 当前应用版本：`v0.2.24`。
- 审计源码基线（当前 main）：`1a37d5cb19c0561f8944649ec53b019e0091c830`。
- PR #16 HEAD：`a712569e2bb1c2b5190258e2b7e4b7b19dae754d`。
- PR #16：Open，`mergeable=true`，`behind_by=0`，5 个 Markdown 文件，313 行新增、0 行删除。
- CI Run #51：成功，且其 `head_sha` 与 PR #16 当前 HEAD 完全一致。
- 本次审计未发现实际凭据、Token、Cookie、密码或 NAS 私有路径被提交进 PR diff。
- PR #16 合并不会触发 Docker Hub 发布工作流，也不会更新 `latest` 或开发镜像标签；CI 工作流会因 main push 再执行一次。

**PR #16 终审建议：有条件 ACCEPT，先修正文档中的少量准确性问题，再批准合并。当前不合并。** 主要问题是执行报告未准确列出最终 HEAD SHA、文件清单漏列报告自身，以及 PROJECT_STATUS 的 Actions 状态仍写“待查询”。另需补充 SECURITY.md 对现有 Provider 凭据 API 暴露和明文存储风险的说明。它们不构成业务源码问题，但与本次治理文件的准确性直接相关。

**v0.2.25 核心结论：** 当前最重要的安全根因不是缺少某一个安全 Header，而是管理面没有认证边界：所有 `/api/admin/*` 路由都可直接访问；其中配置 API 会返回 Provider 凭据，凭据又以明文 JSON 存在 SQLite 状态中。应先建立统一认证/授权边界，再处理 CSRF、密钥保护、迁移与恢复，最后接入供应链扫描。不得先做 UI 美化或大规模重构。

## 1. PR #16 合并前实时审核

### 1.1 GitHub 状态与基线

| 项目 | 实时结果 |
| --- | --- |
| Repository | `wstxwd007/subtitlehub` |
| PR | [#16](https://github.com/wstxwd007/subtitlehub/pull/16) |
| Base ref / SHA | `main` / `1a37d5cb19c0561f8944649ec53b019e0091c830` |
| 当前 main SHA | `1a37d5cb19c0561f8944649ec53b019e0091c830` |
| Head ref / SHA | `docs/project-governance-phase1` / `a712569e2bb1c2b5190258e2b7e4b7b19dae754d` |
| main 是否变化 | 否；当前 main 与 PR base SHA 一致 |
| Compare | `ahead_by=7`, `behind_by=0`, `status=ahead` |
| GitHub mergeable | `true` |
| PR state | Open；未合并 |
| Reviews | 当前未发现已提交的 PR Review |
| Changed files | 5 |
| Diff stats | +313 / -0 |

GitHub 的 `mergeable=true` 表示当前 API 计算结果没有合并冲突；仍应在合并前重新刷新一次 PR 与 main 状态。分支保护 API 返回 403（当前连接无法读取经典 branch protection），因此不能据此断言 main 的经典保护规则状态。

### 1.2 CI Run #51 最终证据

- [GitHub Actions Run #51](https://github.com/wstxwd007/subtitlehub/actions/runs/46243992035)
- Workflow：`CI`（`.github/workflows/ci.yml`）
- Event：`pull_request`
- PR：#16
- `head_sha`：`a712569e2bb1c2b5190258e2b7e4b7b19dae754d`
- `base_sha`：`1a37d5cb19c0561f8944649ec53b019e0091c830`
- Run status：`completed`
- Conclusion：`success`
- Job `verify`：`completed / success`

所有步骤成功：Set up job、Checkout、Node、Go、Verify frontend、Verify backend、Post setup 与 Complete job。前端步骤执行 `npm ci`、`npm run check`、`npm test`、`npm run build`；后端执行 `go test ./...`、`go test -race ./...`、`go vet ./...`。

**Run #51 与 PR 当前 HEAD 精确一致，不是仅凭旧 SHA 推断。** Combined status API 未返回额外 status 项；以 Run #51 的 workflow/job 结果为主要 CI 证据。

### 1.3 五个文件完整 diff 审查

PR 文件均为新增 Markdown，没有删除或改写既有文件：

| 文件 | 新增行 | 审核结论 |
| --- | ---: | --- |
| `AGENTS.md` | 53 | 规则方向正确；`make verify` 的实际内容与 Makefile 相符，但它本身不包含 Race Test，Race 由 GitHub CI 执行 |
| `SECURITY.md` | 48 | 可信 LAN / 不可直接公网暴露的警告正确；安全姿态遗漏配置 API 返回明文 Provider secrets 和 SQLite 明文持久化，建议补充 |
| `SubtitleHub-GitHub-Governance-Phase1-Report.md` | 106 | 有三处报告准确性问题：最终 HEAD SHA 未明确列出；“五个文件”后清单只列四个；仍要求之后再查最新 Actions，但 Run #51 已在最终 HEAD 成功 |
| `docs/PROJECT_STATUS.md` | 67 | v0.2.24 与当前 main 一致；StateVersion=12、media-index=6、identity=3 与架构文档一致；Actions 验收项仍写待查询，已过时 |
| `docs/ROADMAP.md` | 39 | P0–P3 路线清晰；P0 认证、备份、供应链风险排序合理 |

#### 文档事实核对

- v0.2.24：README、`cmd/subtitlehub/main.go`、`web/package.json`、Dockerfile 默认 APP_VERSION 与当前版本资料相符。
- 技术栈：Svelte 5 / TypeScript / Vite、Go、SQLite WAL、Alpine 多阶段 Docker 构建，与当前架构资料相符。
- 持久化版本：`internal/model/model.go` 的 `StateVersion=12`；架构文档记录 media-index v6、media identity v3。
- `make verify`：Makefile 实际执行前端安装/检查/测试/构建、Go test、Go vet；**不执行 `go test -race`**。Race 是 CI workflow 的额外门禁。
- Docker Hub：现有工作流支持 amd64/arm64、OCI 元数据、SBOM/provenance、manifest/version 检查和 smoke test；文档没有要求改变这些机制。
- 安全能力：媒体路径校验、上传/解包边界、临时文件/原子写入等有架构文档与代码支持；但 SECURITY.md 的整体描述不能被理解为全面安全审计或已验证公网安全。

#### 建议的 PR #16 文档修正

1. 在执行报告中写明最终 HEAD SHA 为 `a712569e2bb1c2b5190258e2b7e4b7b19dae754d`；不要只列中间提交。
2. 五文件清单补上 `SubtitleHub-GitHub-Governance-Phase1-Report.md`。
3. 将 PROJECT_STATUS 的 Actions 状态更新为 Run #51 success，并说明 `make verify` 未在本机执行、GitHub CI 已执行完整 verify + race。
4. SECURITY.md 明确指出：当前 `GET /api/admin/config` 会序列化 Provider settings（包含 API Key、Token、Cookie、Password）；配置状态存于 SQLite JSON state，当前没有应用层加密。该说明是当前代码审计事实，不是猜测。
5. 将“日志和用户错误 intended to avoid secrets”改成有限、可验证表述：现有部分路径有脱敏，但全局日志/错误路径尚未证明具备完整统一脱敏。

以上建议是合并前文档修正，不要求改业务源码。

### 1.4 敏感信息检查

- PR diff 未发现真实 API Key、Token、Cookie、密码、私有 URL、NAS 路径或真实日志样本。
- 文档中出现的 GitHub 仓库地址、公开镜像名、环境变量名称属于项目配置说明，不是凭据。
- 但 SECURITY.md 当前遗漏了“运行时 API 暴露 Provider secrets”与“SQLite 明文存储”两项风险；应补充，避免读者误以为 Provider secrets 仅在内部存储。

### 1.5 合并对 Docker Hub 的影响

已检查 `.github/workflows/docker-publish.yml`：

- 触发器为 main push、`v*` tag 和 workflow_dispatch。
- main push 配置 `paths-ignore: "**.md", "docs/**"`。
- PR #16 的五个文件全是 Markdown，包含根目录报告文件。
- 因此合并 PR #16 的 main push 不会触发 Docker Hub 工作流；不会构建开发镜像、推送 branch/SHA 标签、更新 `latest`，也不会触发镜像 manifest/smoke test。
- `.github/workflows/ci.yml` 没有 Markdown 路径排除，因此 PR 合并到 main 后会再次运行 CI。
- 本结论只针对这次纯文档 diff；若同一 push 混入任何非忽略文件，必须重新判断。

**额外发现：** `docs/DOCKER_HUB.md` 写着手动运行 workflow_dispatch 不覆盖 latest；但 workflow 的 latest 条件是 `github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/v')`。如果从 main 分支手动运行且 Docker Hub secrets 已配置，当前 metadata 可能包含 `latest`。这属于既有发布文档/工作流语义不一致，不影响 PR #16 的合并触发判断；建议在 v0.2.25 发布文档任务中修正并测试，避免误操作。

## 2. v0.2.25 当前真实源码基线

### 2.1 版本与架构

| 项目 | 当前值 |
| --- | --- |
| App version | 0.2.24 |
| Go module | Go 1.24 |
| Frontend | Svelte 5 / TypeScript / Vite 8 |
| Backend | Go HTTP server |
| Persistence | SQLite WAL，单行 JSON state |
| SQLite StateVersion | 12 |
| media-index version | 6 |
| media identity version | 3 |
| Container | Alpine runtime，BuildKit multi-stage |
| Image | Docker Hub `wstxwd007/subtitlehub` |
| Platforms | linux/amd64、linux/arm64 |

### 2.2 当前关键文件与根因

| 文件 / 模块 | 当前行为与 v0.2.25 关注点 |
| --- | --- |
| `internal/server/server.go` | 注册所有 `/api/admin/*` 路由；middleware 目前设置安全响应头、Cache-Control、panic recovery 和日志，没有认证、授权、Origin/Host 校验 |
| `internal/server/admin.go` | `GET /api/admin/config` 直接返回 `s.app.Configuration()`；PUT 更新后也返回完整 Configuration；必须改为不含 secret 值的响应 DTO |
| `internal/server/helpers.go` | JSON body 上限 2 MiB，已有请求解析保护；需要在统一 middleware 做身份、CSRF、Host/Origin 校验，不要在每个 handler 重复实现 |
| `internal/app/app.go` | Configuration clone 返回完整 Provider settings；UpdateConfiguration 对部分空字段做保留，但 SubHD Cookie / custom Cookie 的更新语义不统一；State migration 当前以 normalize 后覆盖版本号为主 |
| `internal/model/model.go` | Provider API Key、Token、Cookie、Password 字段直接 JSON 序列化；StateVersion=12 |
| `internal/store/sqlite.go` | SQLite WAL、NORMAL synchronous、5 秒 busy timeout；app_state 单行保存 JSON；没有在线备份/恢复 API，也没有凭据加密层 |
| `cmd/subtitlehub/main.go` | 服务启动、HTTP 超时与日志初始化；尚无 auth bootstrap/recovery CLI 或认证配置装配 |
| `web/src/App.svelte` | 目前直接读取/编辑 Provider secret 字段；需要登录/首次初始化状态和 secret-presence/clear 语义，不应重构整个 UI |
| `internal/providers/providers.go`、`internal/providers/subhd.go` | Provider 使用 API Key/Token/Password/Cookie；多处错误路径记录原始 error 或将 provider error 返回 UI，需统一脱敏并验证 |
| `scripts/entrypoint.sh` | 默认 UMASK=022，并将 /data chown 给 PUID/PGID；数据库文件权限需要单独收紧，不能简单全局改成 077 而破坏 NAS 字幕文件权限 |

## 3. 已确认安全风险及根因

### P0 — 管理面没有内建认证

- 所有管理路由都挂在 `/api/admin/*`，当前没有登录、会话或统一授权 middleware。
- 这些 API 能读取配置、媒体路径、下载历史、任务、Provider 状态，也能更新配置、触发扫描/下载、上传和删除字幕。
- 只要网络可达服务端口，就可以直接调用管理 API；可信 LAN 限制只是部署约定，不是代码强制边界。
- 根因：`Server.middleware` 只有响应头/日志等通用逻辑，没有身份认证与授权策略。

### P0 — Provider 凭据通过配置 API 返回

- `adminConfig` 直接返回 `App.Configuration()`。
- `model.OpenSubtitlesSettings` 包含 api_key/password；ASSRT 包含 token；SubHD 包含 cookie；custom provider 也可包含 cookie/token/api_key/password。
- JSON tags 没有阻止这些值进入 `GET /api/admin/config` 响应；PUT 成功后的响应同样会回传完整配置。
- 由于当前管理 API 无认证，网络可达者可能直接读取已配置的 Provider 凭据。
- 现有 server test 检查了旧 account 字段，却没有断言 Provider secrets 不会出现在 config response。

### P1 — Provider 凭据在 SQLite state 中明文持久化

- Provider settings 属于 `model.State`；`Store.Save` 对整个 state 执行 json.Marshal 后写入 `app_state.data`。
- 当前没有字段级加密或外部密钥管理。
- `/data/subtitlehub.db`、WAL 及备份若被复制，Provider credentials 会随 JSON state 暴露。
- `/data` 创建默认权限为 0755，entrypoint 默认 UMASK=022；SQLite 文件实际权限需在目标 NAS 实测，但代码没有主动把数据库/sidecar 收紧为 0600。应增加权限测试与显式保护。

### P1 — CSRF / Origin / Host / 代理信任边界缺失

- 当前 middleware 没有验证 Origin、Referer、Host 或 Fetch Metadata。
- 没有 CORS allowlist，也没有可信反向代理配置；当前未开放 CORS 不等于已经有 CSRF 防护。
- 引入 Cookie session 后，如果不增加 CSRF 防护，浏览器可能被诱导向 NAS 发起有副作用的请求。
- 不得盲目信任任意客户端提交的 `X-Forwarded-For`、`X-Forwarded-Host` 或 `X-Forwarded-Proto`。

### P1 — 凭据脱敏/更新语义不完整

- 当前配置 API 会返回原始 secret。
- `UpdateConfiguration` 对 OpenSubtitles APIKey/Password、ASSRT Token 和部分 custom Token/APIKey/Password 做“空值保留”处理；SubHD Cookie 与 custom Cookie 没有同样完整的一致语义。
- Provider 层存在记录原始错误对象的路径；目前不能证明所有 provider error、诊断事件、任务错误和 API 错误都经过统一脱敏。
- 不能只做字符串替换；应集中处理 Authorization、Cookie、Bearer、API Key、密码、URL query secret 等格式，并对日志/错误输出使用 allowlist。

### P1 — 首次安装、升级和恢复没有认证状态迁移方案

- 当前 StateVersion=12，没有管理员账户、密码 hash 或 session 状态。
- v0.2.25 若简单启用认证而不提供 bootstrap，会造成用户无法登录；若升级时仍保留匿名 API，则失去安全目标。
- 必须让旧版本升级后进入受控 setup-pending 状态，未初始化时锁定所有 admin API；不能让任何 LAN 用户无凭据抢先注册。

### P1 — SQLite 备份/恢复缺少正式机制

- Store 目前仅实现 Open/Load/Save/Close；没有一致性备份 API、恢复校验或升级前自动快照。
- SQLite 正在使用 WAL；直接复制主 DB 文件而遗漏 WAL/SHM 可能得到不一致备份。
- 当前 state migration 在启动时执行并 persist；没有明确的 migration backup/rollback 协议。
- v0.2.25 引入 auth state 与加密凭据后，必须先完成备份和恢复，再允许迁移。

### P2 — 供应链扫描与 main 门禁治理缺口

- 当前 `.github` 下存在 CI、Docker Hub、Docker Hub overview、GitHub Release workflows；没有 `.github/dependabot.yml`。
- 未发现专用 govulncheck、npm audit/dependency review 或容器镜像漏洞扫描 workflow。
- GitHub Rulesets API 当前返回空数组；经典 branch protection API 对当前连接返回 403，因此经典保护状态无法确认。
- 不得把“API 无权限读取”写成“main 一定没有保护”；应由仓库维护者在设置页复核。

## 4. v0.2.25 推荐方案

### 4.1 单管理员身份认证

- 保持单用户家庭 NAS 产品定位，不引入多租户/RBAC。
- 首次设置创建一个本地管理员；登录后使用服务端验证的 opaque session token。
- 密码使用 Argon2id（使用轻量、成熟的 Go crypto 实现；参数按 QNAP CPU/RAM 实测，不硬编码过高内存成本）。密码只保存 hash + salt + 参数，不可逆存储。
- Session token 使用密码学安全随机数；数据库只保存 token hash、创建/过期时间、最近活动和撤销状态。
- Cookie 使用 HttpOnly、SameSite=Lax/Strict、Path=/、不设置 Domain；HTTPS 下 Secure=true。HTTP LAN 模式必须明确提示凭据和 session 不具备传输加密，不应被宣传为公网安全。
- 密码变更、管理员重置、登出全部设备时撤销旧 session；设置 idle timeout 与 absolute lifetime；session 列表有上限。
- 登录失败限速采用基于真实 RemoteAddr 的 per-IP + global limiter、指数退避和短时锁定；仅当 RemoteAddr 属于显式可信代理 CIDR 时才解析代理链。不能信任任意 X-Forwarded-For。

### 4.2 首次安装与 v0.2.24 升级

- 新安装和旧版本升级统一进入 `setup_pending`；在管理员完成初始化前，所有 `/api/admin/*` 都返回明确的 setup-required 状态。
- 首次初始化必须提交一次性 bootstrap secret；不能仅凭“第一个访问页面的人”自动成为管理员。
- 推荐在 /data 生成随机一次性 token 文件，权限 0600、owner 与容器 PUID/PGID 一致；QNAP 管理员通过 `docker exec` 读取后在初始化页面输入。也可支持显式注入的 `SUBTITLEHUB_BOOTSTRAP_TOKEN`，但成功初始化后必须轮换/移除。
- token 只允许使用一次，成功后立即作废；不能写入普通日志、overview、错误响应或浏览器 localStorage。
- 增加受控恢复方式（优先本机 CLI/容器 exec 的 recovery command，或另一个一次性 recovery token 文件）；不得提供无需宿主机控制权即可触发的 HTTP 后门。
- 旧 StateVersion=12 数据必须保留媒体设置、Provider、历史任务、下载记录、Identity/Grade、BDMV 信息和媒体索引；迁移前创建可验证备份。
- 对旧安装不要静默跳过认证，也不要因为认证初始化失败删除 /data。启动时显示清晰恢复提示，保留原数据库。

### 4.3 Session / API 授权 / CSRF

- 将认证放在统一 middleware，使用明确的 public allowlist：`/healthz`、认证状态查询、login、bootstrap；其余管理 API 默认 require admin session。
- 不要依赖“路径包含 /admin”这种松散字符串判断；以路由注册时的 route policy 或明确分组实现，避免新增 API 漏加授权。
- 所有读写 admin API 均需授权；认证状态、setup 状态和 healthz 只暴露最少信息。
- 对 POST/PUT/PATCH/DELETE 验证 Origin 与 Host；使用 session-bound CSRF token（请求头提交），并结合 SameSite cookie 与 Fetch Metadata。Login/bootstrap 也要做 Origin 校验。
- 默认不开放跨域；不添加 `Access-Control-Allow-Origin: *`。若确有跨域需求，使用精确 allowlist、credentials 规则和 preflight 约束。
- Host allowlist 应支持 NAS IP/域名配置；不接受任意 Host header。反向代理的 forwarded headers 仅在 RemoteAddr 命中 `SUBTITLEHUB_TRUSTED_PROXIES` 后解析。
- 不把 TLS 状态从任意 `X-Forwarded-Proto` 推断；仅信任明确代理。支持 QNAP 反向代理 HTTPS 和直接 LAN HTTP 的兼容策略。

### 4.4 Provider 凭据保护与安全更新

- 建立独立 API DTO：GET config 只返回 `configured=true/false` 或 `secret_present=true/false`，永远不返回原始 secret。
- 更新 API 使用明确语义：字段 omitted/unchanged 表示保留；显式 `set` 更新；显式 `clear` 删除。不要使用固定掩码字符串作为真实凭据，也不要让空字符串含义模糊。
- 统一覆盖内置与 custom Provider 的 API Key、Token、Cookie、Password；修正 SubHD/custom Cookie 当前未统一保留的问题。
- Provider credentials 使用 AES-256-GCM envelope encryption，附带版本/key ID/nonce/ciphertext，并把 provider ID + field name 作为 AAD，避免密文跨字段替换。
- 主密钥优先由 QNAP Container Station 环境变量/外部 secret 注入；可为 NAS 易用性提供生成的 0600 key file fallback，但必须明确“密钥与 /data 同卷只能防止单独数据库副本泄露，不能防止整个卷一起被盗”。备份必须同时保护数据库与密钥。
- 密钥缺失、格式错误或无法解密时 fail closed：不把密文当明文发给 Provider、不静默清空凭据；界面提示重新提供密钥或执行恢复。
- 对 Provider errors、任务消息、诊断事件、logger attributes 做统一 redaction；禁止记录完整 request headers/body、Authorization、Cookie、密码或签名下载 URL。日志优先记录 provider、operation、status、host、request id 等 allowlist 字段。
- 所有 secret 字段增加 canary tests：在 GET config、PUT response、provider errors、task records、logs 中都不能出现明文 canary。

### 4.5 SQLite 状态迁移、备份和恢复

- StateVersion 从 12 增量升级到 13（如实现中需要拆分，可按 13/14 顺序，但每一步必须独立、可重复、可测试）。
- 把迁移改为显式 version switch：逐版迁移、未知未来版本拒绝启动、迁移完成后原子持久化；不能仅无条件覆盖版本号。
- 迁移前创建一致性 SQLite backup；优先使用 SQLite Online Backup API，而不是运行中只复制 `subtitlehub.db`。
- 备份文件使用 0600 权限，包含 metadata（源版本、目标版本、时间、校验和）；提供恢复校验与失败回滚路径。
- 对 SQLite DB、WAL/SHM 文件设置最小权限；不要全局把 UMASK 改成 077，因为这可能影响 NAS 字幕文件的可读权限。
- 保持 WAL、现有 state row、media-index v6 和 media identity v3；本次认证迁移不应重算 Identity/Grade 或 BDMV 逻辑索引。
- 回滚到 v0.2.24 时不能直接拿已经启用认证/密文的新数据库启动旧二进制：旧版本没有认证 middleware。必须先停容器、隔离网络、恢复升级前备份，再启动旧镜像。文档要明确这一点。

### 4.6 Dependabot / Go / npm / 容器扫描

- 新增 `.github/dependabot.yml`：gomod、npm、docker、github-actions，按周检查并限制并发 PR；按依赖生态分组，避免刷屏。
- CI 增加 `govulncheck ./...`；npm 使用 lockfile 和 `npm audit --audit-level=high`，对误报/暂不可修复项走显式例外记录，不得直接忽略高危漏洞。
- 容器扫描覆盖最终 Docker image 的 amd64/arm64 manifest。建议先推送不可变的 Docker Hub candidate SHA tag，扫描及 smoke test 通过后再晋升正式版本/latest aliases；不新增 GHCR。
- 不要在正式标签已更新后才把漏洞扫描当成发布 gate。候选 tag 可保留短期，正式 tag promotion 必须在扫描与双架构 smoke test 后执行。
- 扫描摘要优先写入 GitHub Actions job summary；不上传重复的大型 artifact。保留现有 npm/go 缓存和 BuildKit gha cache，继续使用短保留期。
- 保留现有 CI、Race、Dockerfile tests、multi-arch build、manifest/version verification、SBOM/provenance 与 Smoke Test；新增检查只能增加门禁，不可替换或削弱原有门禁。

### 4.7 main 分支保护建议

当前 Rulesets API 返回空列表；经典 branch protection 查询被当前连接拒绝，故经典保护状态未知。建议维护者在 GitHub Settings 中复核并配置：

1. main 禁止直接 push，必须通过 PR。
2. Required status check 至少包含 `CI / verify`；安全扫描 workflow 加入后再将其加入 required checks。
3. Require branches to be up to date（若会造成频繁 rebase，可按维护体验评估）。
4. 禁止 force push 与 branch deletion。
5. 个人维护者场景不要强制要求“另一个 reviewer”导致 owner 无法合并；可先强制 CI + PR，待有第二位 reviewer 再加 1 approval。
6. 不允许绕过必需检查的管理员例外，除非维护者明确接受应急 bypass 规则。
7. 不在本次任务中修改这些仓库设置。

## 5. v0.2.25 具体文件与模块变更清单

| 文件 / 模块 | 计划变更 |
| --- | --- |
| `cmd/subtitlehub/main.go` | 启动前解析 auth bootstrap/recovery 配置；加入本机 recovery 子命令或受控 exec 路径；保持现有 HTTP timeouts |
| `internal/server/server.go` | 统一认证 middleware、public route allowlist、路由策略、Host/Origin/CSRF/代理信任校验 |
| `internal/server/admin.go` | 配置读写改用 secret-safe DTO；所有 admin handlers 受统一授权保护 |
| `internal/server/auth.go`（新增） | setup status、bootstrap、login、logout、password change、session validation |
| `internal/server/security.go`（新增） | CSRF token、Origin/Host allowlist、trusted proxy parsing、security response helpers |
| `internal/app/app.go` | State migration、认证状态访问、Provider secret patch/clear semantics、密钥初始化和持久化协调 |
| `internal/model/model.go` | StateVersion 13、AuthState/Session/EncryptedSecret envelope 数据结构 |
| `internal/store/sqlite.go` | Online Backup API、备份校验/恢复、DB file permission、必要的 session persistence |
| `internal/providers/providers.go`、`internal/providers/subhd.go` | Provider secret 解密注入、错误/log redaction、禁止输出敏感 URL/header |
| `web/src/App.svelte` | 只增加 setup/login gate、401 session expiry handling、secret configured/replace/clear；保留当前设置布局与 UI |
| `web/src/auth-state.ts`（新增） | 认证状态、CSRF token 和 session lifecycle 的小型状态模块 |
| `web/test/*` | 登录/初始化、状态恢复、secret DTO、前端 session 失效测试 |
| `internal/server/*_test.go` | route authorization、CSRF、Host/Origin、rate-limit、secret leakage integration tests |
| `internal/app/*_test.go` | v12→v13 migration、provider secret update/clear、旧配置兼容测试 |
| `internal/store/*_test.go` | WAL backup/restore、权限、损坏备份拒绝、迁移失败回滚 |
| `.github/dependabot.yml`（新增） | Go/npm/Docker/GitHub Actions dependency updates |
| `.github/workflows/ci.yml` | 新增 govulncheck、npm audit、必要的 dependency review；保留当前 verify/race |
| `.github/workflows/security-scan.yml`（新增或整合） | 周期性与 PR 安全扫描；Docker Hub candidate image 扫描和摘要 |
| `.github/workflows/docker-publish.yml` | 仅在需要时调整 candidate → scan → promote 顺序；保留 Docker Hub、多架构、SBOM/provenance、manifest、smoke test |
| `Dockerfile`、`Makefile`、`web/package.json`、`cmd/subtitlehub/main.go`、`internal/providers/providers.go` | 版本发布时统一更新到 0.2.25；避免遗漏 APP_VERSION、provider UA 和 workflow dev version |
| `docs/DOCKER_HUB.md`、`docs/QNAP_UPGRADE.md`（新增） | 修正 workflow_dispatch/latest 说明；新增备份、升级、初始化、恢复和回滚说明 |

以上是候选修改清单，不代表本次已修改这些文件。

## 6. 测试矩阵与验收标准

| 范围 | 必测用例 | 验收标准 |
| --- | --- | --- |
| Password | Argon2id hash/verify、错误密码、参数边界 | 不存明文；QNAP 目标设备登录耗时和内存可接受 |
| Bootstrap | 新安装、缺 token、错误 token、成功一次、重复使用 | 未初始化前 admin API 全部锁定；token 一次性失效 |
| Upgrade | v0.2.24 StateVersion=12 → 新版本 | 原配置、Provider、任务、下载、索引、Identity/Grade/BDMV 全保留 |
| Session | 登录、登出、过期、idle timeout、绝对过期、密码修改、撤销 | token 高熵；DB 只存 hash；撤销立即生效 |
| Authorization | 每个 admin GET/POST/PUT 路由未登录/已登录 | 未登录统一 401/423；不能遗漏新增路由 |
| CSRF | hostile Origin、缺失 Origin、Referer fallback、跨站 form、错误 token | 所有有副作用请求被拒；同源正常操作 |
| Host/proxy | Host injection、DNS rebinding host、伪造 X-Forwarded-*、可信 proxy | 默认不信任 forwarded headers；allowlist 生效 |
| Rate limit | 暴力登录、多个 IP、代理伪造、重启 | per-IP + global 有效；不产生无限持久化数据 |
| Provider secrets | config GET/PUT、set/unchanged/clear、内置/自定义 provider | API response 不含 secret 值；空字段不会意外清空；明确 clear 可用 |
| Redaction | secret canary 出现在 provider error/task/log/diagnostics | 全部输出不含 canary、Authorization、Cookie、签名 URL |
| Encryption | AES-GCM 正常解密、密文篡改、key 缺失、key rotation | 篡改/错 key fail closed；不把密文发给 Provider |
| SQLite | WAL backup、restore、损坏 DB、磁盘满、迁移中断 | 备份可验证；失败可回滚；不丢 state |
| Store regression | State v12 fixtures、未知未来版本、重复迁移 | migration 幂等、未知版本拒绝、不破坏旧 JSON |
| Frontend | setup/login、移动端、401 refresh、密码错误/锁定 | 不保存密码/session 到 localStorage；不重构既有页面 |
| Go quality | `go test ./...`、`go test -race ./...`、`go vet ./...`、`govulncheck ./...` | 全部通过 |
| Web quality | `npm ci`、`npm run check`、`npm test`、`npm run build`、`npm audit` | 全部通过或有经审阅的明确例外 |
| Docker | official Dockerfile build amd64/arm64、manifest/version、SBOM/provenance、smoke test、Trivy | 两架构均无未处理 Critical/High；全部既有门禁通过 |
| QNAP 实机 | fresh install、v0.2.24 upgrade、PUID/PGID、HTTP LAN、HTTPS proxy、reboot、backup/restore、rollback | 维护者实际验收；未实机验收不得发布正式版 |

### 保留的质量门禁

- CI 前端 check/test/build 不变。
- CI Go test + race + vet 不变。
- Dockerfile 的前端测试、Go test/vet 不变。
- Docker Hub multi-arch amd64/arm64、manifest/version 验证、SBOM/provenance 和 smoke test 不变。
- 新增 security scan 作为额外 required gate；不得用扫描替换已有测试。
- 任何失败均定位修复，不允许删除或 skip 原有门禁来节省额度。

## 7. GitHub Free 环境执行策略

- 不新增 GHCR，不引入新的镜像仓库。
- 依赖扫描以 Dependabot PR + Actions workflow 为主；不定期重复构建相同镜像。
- npm/setup-go 缓存与 BuildKit `type=gha,mode=min` 缓存继续复用。
- 安全扫描输出 job summary；不上传重复的 npm audit JSON、完整镜像 tar、构建日志 artifact。
- Docker build record 保留期继续短期设置；不通过删减 CI/Race/Smoke Test 降低 Actions 使用。
- Docker 容器扫描尽量对同一个 candidate digest 扫描 amd64/arm64，扫描通过后再 promote Docker Hub 版本/latest 标签。
- Dependabot 分组和每生态 PR 数量上限，避免每个 patch 版本都单独创建 PR。
- 主 CI 在 PR 上运行，merge 后 main 再运行；Docker 发布 workflow 仍只对 main/tag/manual 条件触发。
- 任何 artifact 清理都不能删除诊断所需的最新失败证据；优先控制保留期与避免重复上传。

## 8. 开发顺序与验收门槛

1. **Phase A — 合并 Phase 1 治理文档**：先修 PR #16 文档问题并由用户批准合并；不碰源码。
2. **Phase B — v0.2.25 安全设计与测试契约**：确定 bootstrap、session、proxy、secret API、master key、backup/restore 的接口和威胁模型；先写测试用例和迁移 fixture。
3. **Phase C — Auth / session / route authorization**：先建立 setup-pending、bootstrap、login、logout、统一 admin authorization；全部 admin route matrix 测试通过。
4. **Phase D — CSRF / Host / proxy / rate limit**：补来源校验、可信代理、登录限速、会话过期和撤销测试。
5. **Phase E — Provider secrets + SQLite migration/backup**：安全 DTO、显式 set/clear、AES-GCM、v12→v13 迁移、在线备份和恢复演练；这是风险最高阶段，单独 PR。
6. **Phase F — Security supply chain gates**：Dependabot、govulncheck、npm audit、容器扫描；保留原 CI 和 Docker Hub release 流程。
7. **Phase G — QNAP docs + real-device acceptance**：补升级/备份/恢复/回滚手册，在真实 QNAP 上测试 fresh install 与 v0.2.24 upgrade；没有实机验收不打正式 tag、不发布正式镜像。
8. **Release gate**：所有 CI、Race、security scan、双架构 build、manifest、SBOM/provenance、smoke test 和 NAS 实机验收均通过后，才允许发布 v0.2.25。

## 9. 明确不做的事项

- 不更换 Go + Svelte + SQLite 架构。
- 不引入 GHCR。
- 不重写 Identity / Release Fit / Grade / Quality 或 BDMV 逻辑。
- 不做无关 UI 重构。
- 不升级大量无关依赖。
- 不改仓库设置或 main protection，除非维护者另行批准。
- 不合并 PR #16，不修改业务源码，不发布正式版本，不触碰生产 NAS。

## Appendix A — PR #16 完整 GitHub diff

以下内容由 GitHub PR #16 当前 patch 原样读取，按五个文件完整列出。该附录用于终审留档；不是建议把这些差异再次应用到 main。

### `AGENTS.md`

```diff
@@ -0,0 +1,53 @@
+# AGENTS.md — SubtitleHub 开发协作规范
+
+本文件是仓库内 AI 编码代理与自动化开发工具的统一协作约定。若用户/维护者在当前任务中给出更严格的明确要求，应遵循更严格要求；不得把本文件理解为授权执行生产操作。
+
+## 1. 项目边界与事实来源
+
+- 先阅读 `README.md`、`docs/ARCHITECTURE.md`、`docs/API.md`、`docs/DOCKER_HUB.md`，以及与任务直接相关的专题文档。
+- 以当前目标分支最新提交和实际源码为准；文档中的版本号、接口、目录、默认值、测试命令和发布行为必须由当前代码/工作流验证，不能从旧对话或旧版本推断。
+- SubtitleHub 是自托管 NAS 字幕聚合管理服务。不得把“字幕搜索成功”误述为“字幕身份/时间轴正确”，也不得把未知证据推断为确定结论。
+- 任何不确定的行为、兼容性或安全属性均明确标记为“待验证/未知”，不要伪造测试结果。
+
+## 2. 变更原则
+
+- 优先最小、可审查、可回滚的变更；避免无关重构、依赖升级和格式化全仓库。
+- 保持现有 API、SQLite 状态迁移、媒体索引、配置和历史数据向后兼容。涉及持久化格式或索引算法时，先检查版本字段、迁移/重建路径和旧数据行为。
+- 媒体文件操作必须沿用服务端路径边界校验、符号链接防护、大小限制、临时文件与原子写入等既有安全机制；不得新增任意路径读写入口。
+- Provider 故障必须隔离；不得绕过限流、验证码、鉴权或上游站点访问控制。
+- 保留身份等级、片源适配、字幕质量等证据分层；不得把 legacy score 当作可信身份等级，也不得让弱证据覆盖明确身份冲突。
+- 前端变更需考虑桌面与窄屏布局、加载/失败状态和旧 API 响应兼容性。
+
+## 3. 质量门禁
+
+- 正式验证入口为 `make verify`：前端依赖安装、Svelte/TypeScript 检查、前端测试与生产构建、Go 测试和 `go vet`。
+- 触及 Docker 构建、镜像或发布时，额外检查官方 `Dockerfile` 的独立测试门禁、multi-arch 构建与镜像验证；不得以可选 `docker-fast` 代替正式验证。
+- 不得删除、跳过、弱化或伪造现有质量门禁。确需调整时必须说明原因、覆盖范围和等价/新增验证。
+- 文档-only 变更应检查 Markdown 链接、命令/路径/版本与当前仓库的一致性；如果 Actions 的 paths-ignore 导致没有 CI 运行，应如实标记为“未触发”，不能写成通过。
+- 在报告中区分本地执行、GitHub Actions 执行、人工审阅和未验证事项。
+
+## 4. Docker Hub 发布保护
+
+- 正式镜像仓库为 `wstxwd007/subtitlehub`，当前支持 `linux/amd64` 与 `linux/arm64`；发布规则以 `.github/workflows/docker-publish.yml` 和 `docs/DOCKER_HUB.md` 为准。
+- 不得擅自修改 Docker Hub 登录、标签、multi-arch、OCI 元数据、SBOM/provenance、manifest 验证、smoke test 或 `latest` 更新规则。
+- 不得在普通开发分支推送版本标签、发布镜像或将候选镜像误标为正式版本。
+- Docker 构建逻辑与业务源码无关的文档任务，不应触发镜像发布。
+
+## 5. Git 与审查流程
+
+- 开始前确认仓库、目标分支、最新基线、工作区/已有改动及相关 PR；不要覆盖他人提交。
+- 每项任务使用独立、描述性分支；提交信息说明变更意图。PR 描述应列出范围、验证结果、风险与回滚方式。
+- 未经明确授权不得合并 PR、发布版本、推送生产镜像、修改仓库设置、部署 NAS 或操作生产数据。
+- 不得为了“让 CI 变绿”而删除测试、降低门禁或隐藏失败；失败需定位、记录并保持可复现。
+- PR 合并前由维护者审阅差异、检查门禁和发布影响。
+
+## 6. 安全与隐私
+
+- 不提交 API Key、Token、Cookie、密码、私有下载 URL、媒体路径清单、真实日志或含个人信息的样本。
+- 日志、错误响应和测试 fixture 应脱敏；禁止输出 Authorization、Cookie、密码、JWT 或临时下载链接。
+- 管理 API 当前默认面向可信局域网；除非完成认证、授权、CSRF/来源策略和 HTTPS 等安全设计，不得宣称可安全直接暴露公网。
+- 新增依赖、网络请求、文件访问或外部命令时，评估供应链、SSRF、路径穿越、资源耗尽和命令注入风险。
+
+## 7. 完成定义
+
+任务完成时提供：实际变更文件、基线与 Commit SHA、PR 链接、验证命令/Actions 状态、未完成事项和已知风险。任何没有实际执行的检查必须标为未执行。
```

### `SECURITY.md`

```diff
@@ -0,0 +1,48 @@
+# Security Policy
+
+## Supported versions
+
+Security fixes should target the latest maintained source on the default branch and the latest published SubtitleHub release. The repository currently documents **v0.2.24**. Older releases may not receive security fixes; upgrade only after reviewing the release notes and backing up persistent data.
+
+## Current security posture
+
+SubtitleHub is designed for self-hosted use on a trusted home/NAS network. The following protections are documented in the current implementation:
+
+- Media operations are constrained to configured media roots and validated against real paths; sensitive operations re-check the current media/index relationship.
+- Symlink and ordinary-file checks are used for subtitle deletion and other constrained file operations.
+- Subtitle upload, archive extraction, provider responses and command output have explicit size/count/time bounds.
+- Downloads are written through temporary files and atomic rename after validation.
+- Provider credentials are stored locally in the application SQLite state; logs and user-facing errors are intended to avoid exposing credentials and temporary download URLs.
+- Provider failures, rate limits and cooldowns are isolated rather than bypassed.
+
+These controls reduce risk but do not constitute a formal security certification or guarantee that every deployment is safe.
+
+## Important deployment limitation
+
+**The administration UI and API do not provide built-in user authentication by default.** Treat the service as trusted-LAN software. Do not expose its port directly to the public Internet. For remote access, use a properly maintained reverse proxy or access gateway that enforces authentication and HTTPS, and restrict network reachability. A reverse proxy does not change the application's own trust model.
+
+## Reporting a vulnerability
+
+Please do not publish exploit details, credentials, private media paths, database files, or unredacted logs in a public issue.
+
+Report suspected vulnerabilities privately to the repository maintainer. If GitHub's private vulnerability reporting is enabled for this repository, use the repository **Security** tab to submit a private report. Otherwise, contact the maintainer through an established private channel before public disclosure. Include:
+
+- affected release/commit and deployment context;
+- concise impact and prerequisites;
+- reproducible steps or a minimal proof of concept;
+- sanitized logs, without credentials, cookies, tokens, media names or private URLs;
+- any suggested mitigation.
+
+Allow reasonable time for triage and a coordinated fix before public disclosure. Do not test against systems or media libraries you do not own or have permission to assess.
+
+## Security review checklist for changes
+
+- Validate all user-controlled paths against configured roots after resolving symlinks.
+- Bound request bodies, archive entries, extracted bytes, subprocess output and execution time.
+- Avoid logging Authorization, Cookie, passwords, JWTs, API keys and temporary provider URLs.
+- Preserve provider rate limits, cooldowns and anti-bot/verification boundaries.
+- Review SSRF, path traversal, symlink races, archive traversal, resource exhaustion, SQL handling and unsafe subprocess invocation when relevant.
+- Keep dependencies and GitHub Actions under review; scope CI permissions to the minimum needed.
+- Never commit secrets, production database files, personal media paths or unredacted diagnostic exports.
+
+See [docs/PROJECT_STATUS.md](docs/PROJECT_STATUS.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the documented application boundaries.
```

### `SubtitleHub-GitHub-Governance-Phase1-Report.md`

```diff
@@ -0,0 +1,106 @@
+# SubtitleHub GitHub Governance Phase 1 Report
+
+- Execution date: 2026-11-29
+- Repository: [wstxwd007/subtitlehub](https://github.com/wstxwd007/subtitlehub)
+- Base branch: `main`
+- Base commit: `1a37d5cb19c0561f8944649ec53b019e0091c830`
+- Work branch: `docs/project-governance-phase1`
+- Pull request: [#16 — docs: establish Phase 1 project governance](https://github.com/wstxwd007/subtitlehub/pull/16)
+- PR state at report creation: Open, not merged.
+
+## 1. Actual changes
+
+The following five documentation files were added:
+
+| File | Contents |
+| --- | --- |
+| `AGENTS.md` | AI/developer collaboration rules, source-of-truth requirements, minimal-change and compatibility principles, quality gates, Docker Hub release protections, Git/PR workflow and security constraints |
+| `docs/PROJECT_STATUS.md` | v0.2.24 baseline, architecture, delivered capabilities, state/index versions, residual risks and Phase 1 acceptance state |
+| `SECURITY.md` | Supported-version posture, documented controls, no-built-in-auth limitation, vulnerability reporting and security review checklist |
+| `docs/ROADMAP.md` | Prioritized P0–P3 security, reliability, matching, compatibility and operations roadmap with delivery gates |
+| `SubtitleHub-GitHub-Governance-Phase1-Report.md` | This execution report |
+
+The first four files were committed in four sequential commits. Their final commit (before this report was added) was:
+
+`140ecd411a3881b00c6359997355faaed3eac447`
+
+The report was first committed as `72fe130428aa894bf3216e944222926336ff275b` and corrected in commit `1f1c76595b5079b075bb617d9fa920e9b0b2092f`. The PR head is the authoritative final Phase 1 commit; see the PR for its latest SHA.
+
+## 2. Scope protection
+
+The final PR comparison against the recorded base commit shows exactly five added Markdown files:
+
+- `AGENTS.md`
+- `SECURITY.md`
+- `docs/PROJECT_STATUS.md`
+- `docs/ROADMAP.md`
+
+No business source, application version, Dockerfile, Docker build script, Docker Hub workflow, repository settings, or production environment was changed. No image was built or published. The PR was not merged.
+
+The existing Docker Hub workflow was inspected. It retains its current tags, multi-architecture build, metadata, manifest/version verification and smoke-test behavior. Its Markdown/docs path exclusions remain unchanged.
+
+## 3. GitHub write-capability verification
+
+**Result: Successful**
+
+The connected GitHub identity returned repository permissions including `admin=true` and `push=true`. Actual write operations succeeded:
+
+1. Created `docs/project-governance-phase1` from the recorded main commit.
+2. Created all four governance documents on that branch.
+3. Created PR #16 targeting `main`.
+4. Added this report to the same branch.
+
+This is an end-to-end verification of branch, content and PR write capability—not merely a permission inference. No repository settings or protected-branch rules were changed.
+
+## 4. GitHub Actions
+
+**Result: CI passed**
+
+The PR-triggered GitHub Actions CI run for commit `140ecd411a3881b00c6359997355faaed3eac447`:
+
+- Workflow: `CI`
+- Run: [#48](https://github.com/wstxwd007/subtitlehub/actions/runs/46243588952)
+- Final status: `completed`
+- Conclusion: `success`
+- Job: `verify` — success
+
+Completed steps:
+
+- Frontend: `npm ci`, `npm run check`, `npm test`, `npm run build` — passed.
+- Backend: `go test ./...`, `go test -race ./...`, `go vet ./...` — passed.
+
+The Docker Hub workflow was not invoked by the documentation-only diff because its existing path filters exclude Markdown and `docs/**`. This is expected and avoids unnecessary image publication. No Docker build or publish was attempted.
+
+A subsequent CI run for the report revision also completed successfully:
+- Run: [#50](https://github.com/wstxwd007/subtitlehub/actions/runs/46243805096)
+- Commit: `1f1c76595b5079b075bb617d9fa920e9b0b2092f`
+- Conclusion: `success`; frontend and backend verification steps both passed.
+
+Run #48 validates the four governance documents; Run #50 validates the report revision present at its commit. The final metadata correction is a further Markdown-only update; check the PR's latest Actions run for its corresponding validation.
+
+## 5. Acceptance and outstanding items
+
+| Item | Result |
+| --- | --- |
+| New AI development standard | Completed |
+| Project status document | Completed |
+| Security policy | Completed |
+| Roadmap | Completed |
+| Dedicated branch and PR | Completed |
+| GitHub write capability | Verified by successful writes |
+| PR CI for governance documents | Passed |
+| Docker Hub release workflow preserved | Verified by unchanged workflow file |
+| Docker image build/publish | Not run; out of scope |
+| Full NAS/production validation | Not run; explicitly out of scope |
+| PR review and merge | Outstanding; intentionally not performed |
+
+### Remaining work
+
+- Review and merge PR #16 when the maintainer is ready; this task did not authorize merging.
+- Re-check CI for the latest PR head after this report commit is added.
+- Future roadmap work should be implemented in separate scoped PRs with the stated quality gates.
+- Revisit the documented lack of built-in administration authentication before any public-facing deployment.
+
+## 6. Final statement
+
+Phase 1 document creation, branch creation, PR creation and GitHub write capability verification succeeded. The CI run for the four governance documents passed. The PR remains open and unmerged. Docker Hub publishing and production systems were left untouched.
```

### `docs/PROJECT_STATUS.md`

```diff
@@ -0,0 +1,67 @@
+# SubtitleHub 项目状态
+
+> 状态基线：`main` 最新提交 `1a37d5cb19c0561f8944649ec53b019e0091c830`（2026-11-29 UTC）。本文件记录本次治理审计可从仓库内容确认的事实；未实际运行的测试不标记为通过。
+
+## 当前版本与交付形态
+
+- 应用版本：**v0.2.24**（README、前端 package metadata 与 Dockerfile 默认 APP_VERSION 一致）。
+- 产品：面向 NAS 的自托管字幕聚合、匹配、下载与本地字幕管理服务。
+- 镜像：`wstxwd007/subtitlehub`，多架构 `linux/amd64`、`linux/arm64`。
+- 持久化：SQLite（WAL）与独立媒体索引快照；容器升级通常保留 `/data`。
+- 发布：GitHub Actions 的 Docker Hub 工作流；版本标签触发正式版本构建，只有符合工作流条件的正式版本/主分支事件才生成 `latest`。详细行为以工作流为准。
+
+## 技术架构
+
+| 层 | 技术/职责 |
+| --- | --- |
+| Web UI | Svelte 5、TypeScript、Vite 8；桌面与移动端管理界面 |
+| API/服务 | Go；同源 HTTP 管理 API、健康检查、静态资源嵌入 |
+| 数据 | SQLite WAL；版本化 JSON 状态；媒体索引独立缓存 |
+| 字幕来源 | SubHD Web、ASSRT、OpenSubtitles；Provider 故障隔离 |
+| 媒体处理 | 本地媒体扫描、NFO/图片读取、ffprobe、MovieHash、归档解包、编码转换、字幕时间轴粗校验 |
+| 容器 | Alpine runtime；Go CGO/SQLite；BuildKit 多阶段构建 |
+| 验证 | `make verify`；Dockerfile 内另有前端、Go test/vet 门禁 |
+
+主要代码边界：`cmd/subtitlehub`、`internal/server`、`internal/app`、`internal/providers`、`internal/matcher`、`internal/subtitle`、`internal/store`、`internal/webui`、`web`。架构细节见 [ARCHITECTURE.md](ARCHITECTURE.md)，接口见 [API.md](API.md)。
+
+## 已完成能力（按当前文档/代码基线描述）
+
+- 多 Provider 搜索与故障隔离，分别管理搜索/下载能力状态、限流和熔断。
+- 分层身份匹配、片源适配、质量排序与自动下载资格控制；未知证据保持未知。
+- 媒体目录索引、增量刷新、缓存复用、媒体忽略、NFO 元数据和本地 artwork 读取。
+- 外挂字幕发现、内嵌字幕轨检测（可选）、字幕上传/保存/删除和安全路径校验。
+- 字幕归档处理、常见编码转换、大小/条目/时间限制及写入前校验。
+- BDMV 逻辑电影识别、MPLS 主播放列表确认、片段证据与保守 MovieHash 策略。
+- 响应式管理 UI、任务/下载历史、诊断日志与健康检查。
+- Docker Hub 双架构发布工作流，包含 OCI 元数据、manifest/版本验证及容器 smoke test（实际执行仍以每次 Actions 记录为准）。
+
+## 版本化状态与兼容性
+
+当前架构文档记录：SQLite StateVersion=12、media-index version=6、media identity version=3。升级/回滚应遵循专题文档，不应手工删除 `/data`。本文件不替代具体版本的迁移说明。
+
+## 遗留风险与限制
+
+1. **管理面认证**：管理页面/API 默认不提供登录认证，面向可信家庭局域网；不得直接暴露公网。远程访问应置于具备身份认证与 HTTPS 的受控反向代理之后。
+2. **上游依赖**：字幕站点可能限流、变更页面结构、要求鉴权或临时不可用；Provider 冷却/降级不能保证上游持续可用。
+3. **匹配正确性**：自动匹配仍可能遇到元数据缺失、同名版本、发行版差异和字幕质量问题；身份等级与时间轴粗校验是风险控制，不是正确性保证。
+4. **内嵌字幕可见性**：ffprobe 可识别可选择轨道；烧录字幕不做 OCR，图像字幕也不保证可编辑或准确识别语言。
+5. **媒体库规模/资源**：大规模 NAS 扫描仍受 CPU、磁盘 I/O、ffprobe 与媒体挂载稳定性影响；应关注诊断日志与扫描耗时。
+6. **供应链与发布凭据**：Docker Hub 发布依赖 GitHub Actions Secrets 和上游 Actions；需定期审查凭据权限、第三方 Action 版本与发布记录。
+7. **测试状态**：本次 Phase 1 为文档治理，没有执行完整 `make verify` 或镜像构建；本 PR 的 CI 状态应以 GitHub Actions 实际结果为准。
+
+## 验收状态（Phase 1）
+
+- [x] 版本、架构和主要能力根据 main 文档核对。
+- [x] 管理 API、媒体文件边界、Provider 与 Docker Hub 发布风险已记录。
+- [x] 后续路线图已建立。
+- [ ] 完整代码质量门禁：本轮未执行。
+- [ ] GitHub Actions：待本次 PR 创建后查询；文档-only 变更可能被发布工作流的 paths-ignore 排除。
+- [ ] PR 审阅与合并：未执行；本次仅创建 PR，不合并。
+
+## 资料索引
+
+- [项目 README](../README.md)
+- [架构说明](ARCHITECTURE.md)
+- [API 规范](API.md)
+- [Docker Hub 发布](DOCKER_HUB.md)
+- [BDMV 专题](BDMV.md)
```

### `docs/ROADMAP.md`

```diff
@@ -0,0 +1,39 @@
+# SubtitleHub Roadmap
+
+本路线图是后续工程规划，不代表相关功能已经实现或已承诺具体发布日期。优先级按风险与稳定性排序；每项进入开发前仍需以当时 main 和实际问题复核。
+
+## P0 — 安全边界与发布可靠性
+
+- [ ] **管理面访问控制方案**：评估内建认证/反向代理信任模型、会话与凭据保护、CSRF/Origin 防护、首次初始化和恢复流程；在方案与威胁模型通过审查前，不改变现有默认行为。
+- [ ] **安全回归用例**：补齐媒体路径穿越、符号链接、归档路径逃逸、超大请求/解压、并发文件操作和临时文件清理等负向测试。
+- [ ] **发布链路审计**：审查 Docker Hub Secrets 最小权限、GitHub Actions permissions、第三方 Action 固定策略、tag 保护和多架构发布可追溯性。
+- [ ] **依赖与镜像治理**：建立定期依赖/基础镜像更新审查；任何升级必须通过现有门禁和双架构构建验证。
+
+## P1 — 可观测性与长期运行稳定性
+
+- [ ] **Provider 变化韧性**：为上游页面/API 结构变化、鉴权失效、限流和下载链路故障完善可诊断错误与契约测试。
+- [ ] **扫描可观测性**：验证大媒体库下增量扫描耗时、缓存命中率、挂载短暂离线恢复与取消行为；避免高频持久化和无界日志。
+- [ ] **任务与诊断治理**：定义日志字段、保留策略、脱敏规则和可导出的最小诊断包，禁止导出凭据/临时 URL/不必要的媒体隐私。
+- [ ] **备份与恢复文档**：补齐 SQLite WAL 一致性备份、/data 恢复演练和版本回滚检查表。
+
+## P2 — 匹配质量与媒体兼容性
+
+- [ ] **身份/发行版证据质量**：持续评估 IMDb/TMDB 层级、MovieHash、Edition、Source、Resolution 和 Release Group 的冲突/未知边界；不以弱证据覆盖硬冲突。
+- [ ] **字幕质量反馈**：研究可解释的用户反馈与错误字幕标记闭环；反馈只作为候选证据，不未经审查自动升级为可信规则。
+- [ ] **媒体格式覆盖**：基于真实需求评估 DVD/VIDEO_TS、特殊容器和更多内嵌字幕格式；优先建立逻辑媒体实体与安全边界，再增加格式识别。
+- [ ] **移动端体验回归**：持续验证 360–430 px 视口、长路径、慢网络、空状态和局部接口失败。
+
+## P3 — 运维体验与开发效率
+
+- [ ] **升级前检查**：提供版本兼容性、持久化数据备份和镜像架构提示，避免误删 /data。
+- [ ] **诊断体验**：完善 Provider 能力状态、最近失败与下一次可重试时间的可读性，同时维持敏感信息脱敏。
+- [ ] **开发者体验**：维护单一正式验证入口、可复现的本地开发环境和清晰的贡献/PR 模板。
+- [ ] **文档同步机制**：版本发布时核对 README、API、架构、专题说明、Security Policy 与镜像元数据的一致性。
+
+## 交付门槛
+
+- 每项功能必须有针对性测试，并通过 `make verify`。
+- 触及 Dockerfile、构建参数、依赖或发布工作流时，额外验证 amd64/arm64 官方构建、镜像元数据和 smoke test。
+- 涉及 SQLite、媒体索引或配置时，提供旧数据兼容/迁移/回滚测试。
+- 涉及媒体文件或 Provider 时，覆盖失败、超时、限流、路径边界和资源上限。
+- 不以 roadmap 勾选代替代码、测试或发布证据；完成状态必须通过 PR/commit 与 CI 记录确认。
```

## 10. 本次执行状态

- 本计划基于 main SHA `1a37d5cb19c0561f8944649ec53b019e0091c830` 创建。
- PR #16 未合并。
- 仅新增本计划文档；未改业务源码、应用版本、Docker 构建逻辑、Actions workflow、仓库设置或生产环境。
- 未执行 QNAP 实机测试、镜像构建或正式发布。
- v0.2.25 仍处于开发准备阶段，待用户批准后再按独立 PR 顺序实施。
