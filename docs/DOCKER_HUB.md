# Docker Hub 发布

正式镜像仓库：[wstxwd007/subtitlehub](https://hub.docker.com/r/wstxwd007/subtitlehub)

## 版本来源

cmd/subtitlehub/VERSION 是源码基线版本。Go 默认版本、Make、源码包、加速构建及工作流版本解析从该文件取值。前端的 npm 清单与锁文件和 Dockerfile 的 ARG 默认值是构建工具所需镜像值，由版本测试检查一致性。显式构建版本同时注入前端、Go 与 OCI 元数据。

稳定与预发布版本从 Git 版本标签取得。Candidate 使用 <源码版本>-candidate.<完整 SHA>，开发镜像使用 <源码版本>-dev.<短 SHA>，PR 构建使用 <源码版本>-pr.<完整 SHA>。Candidate Verification 的分支名单包括 `feat/v0.2.27-candidate-r1` 和 `feat/v0.2.27-candidate-r2`，手动运行要求输入完整提交 SHA，与事件及检出提交逐一比对。

本地 make package 导出双架构 OCI 归档到 .build，正式镜像发布由 Docker Hub 工作流处理。

## 自动构建与推送

`.github/workflows/docker-publish.yml` 在以下情况执行：

- 推送应用源码到 `main`：构建 `linux/amd64` 和 `linux/arm64`，凭据已配置时推送 `main` 与完整 SHA 标签；`main` 是开发通道，不移动稳定 `latest`。仅修改 Markdown 文档或 `docs/` 不会触发镜像构建。
- 推送稳定版本标签 `vX.Y.Z`：构建并推送精确版本、次版本与 `latest`；推送预发布 `v*` 标签（例如 `v0.2.27-rc1`）只发布精确 tag，不移动 `latest`、不创建稳定 semver 别名或 GitHub Release。
- 推送 `candidate-<完整 40 位 commit SHA>`：只发布与该 commit 绑定的 candidate tag、完整 SHA 镜像标签和 candidate 版本标签；工作流拒绝不匹配的 SHA 或已存在的 candidate tag，避免覆盖。镜像只先推送不可变 SHA tag；双架构漏洞扫描、精确 SHA 的 CI 与运行 smoke test 全部通过后，才提升对应的 `main`、稳定版本别名或 candidate tag；稳定 `latest` 仅由正式稳定版本 tag 更新。Candidate 不移动 `latest`、不创建稳定 semver 别名或 GitHub Release。需要重新验证已存在的 candidate 时，使用手动工作流验证 SHA 镜像，不要重用 candidate tag。
- 可从 GitHub Actions 页面手动运行；手动运行只发布所选分支标签（若适用）与完整 SHA 标签，不发布 `latest`、稳定版本标签或 candidate tag，也不会自动创建 GitHub Release。`main` 构建使用 `sha-<40 位 SHA>`；版本/candidate tag 构建使用带版本后缀的 SHA tag，避免同一源码提交的开发版与发布版元数据互相覆盖。正式版本发布必须推送 `vX.Y.Z` tag。

Dockerfile 自身执行前端检查/测试、Go 测试和 `go vet`，发布工作流不会绕过这些门禁。构建使用 GitHub Actions BuildKit 缓存，并为镜像生成 SBOM 与 provenance。

## 一次性配置 Docker Hub 凭据

在 Docker Hub 创建一个仅用于 CI 推送的 Access Token，然后在 GitHub 仓库 Settings → Secrets and variables → Actions → New repository secret 添加：

| Secret | 内容 |
| --- | --- |
| `DOCKERHUB_USERNAME` | Docker Hub 用户名（本仓库预期为 `wstxwd007`） |
| `DOCKERHUB_TOKEN` | Docker Hub Access Token，不是账户登录密码 |

不要把 Access Token 写入源码、工作流文件或聊天消息。凭据未配置时，工作流仍会执行多架构构建，但会明确跳过推送并在 Actions Summary 提示。

## 发布后续版本

Docker Hub 镜像发布由版本 Git tag 触发；GitHub Release 页面是独立的发布说明记录。v0.2.26 是本次开发的正式源码基线。稳定标签按既有门禁处理。后续版本完成 CI 与镜像构建检查后，从项目源码目录执行（将示例版本替换为实际新版本）：

```powershell
git pull origin main
git tag vX.Y.Z
git push origin vX.Y.Z
```

这会触发正式版本构建并发布对应的完整版本、次版本标签以及 `latest`。开发阶段不要创建正式版本 tag。Docker Hub 标签构建成功后，`github-release.yml` 会自动创建对应的 GitHub Release 并生成变更说明。不要重复创建已存在的版本标签；发布前应确认该版本的 CI 与多架构镜像构建全部通过。

## 拉取与运行

```bash
docker pull wstxwd007/subtitlehub:0.2.26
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
```

请将宿主机媒体路径和 UID/GID 替换为 NAS 实际值，并持久保留 `/data`。
