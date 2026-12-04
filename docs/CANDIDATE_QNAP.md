# v0.2.27 Candidate R1 QNAP 验收与回滚

本流程只使用 Candidate 镜像归档，不推送外部镜像仓库，不覆盖 `latest`，也不创建正式 Release。当前 QNAP 为 x86 平台时使用 AMD64 归档；ARM64 归档用于独立架构构建验证。

## 取得 Candidate

在 GitHub Actions 中打开 **Candidate Verification**，选择待验收的候选分支，例如 `feat/v0.2.27-candidate-r2`，并输入完整提交 SHA。只有 AMD64、ARM64 构建、两份 Trivy 扫描和各自烟测均通过，工作流才会上传一个保留 1 天的 Artifact，内含两个 Docker 归档和 SHA256SUMS。

下载 Artifact 并校验：

```sh
sha256sum -c SHA256SUMS
docker load -i subtitlehub-amd64.tar
docker image inspect wstxwd007/subtitlehub:0.2.27-candidate.<full-commit-sha> --format '{{json .Config.Labels}}'
```

镜像标签包含构建所用的完整 Git SHA。不要将其重新标记为 `latest`。

## 升级前准备

在 QNAP Container Station 中记录现有 SubtitleHub 容器的镜像、端口、环境变量、网络和 `/data` 挂载配置。先确认现有 `/data` 挂载可写且有足够空间。不要删除或清空 `/data`。

如果当前服务已使用加密凭据格式（v0.2.25 起），先创建一致性备份：

```sh
docker exec subtitlehub /usr/local/bin/subtitlehub admin backup --destination /data/backups/pre-candidate-YYYYMMDD-HHMMSS.db
```

该命令使用独立只读 SQLite 连接和 Online Backup API，可在服务运行时捕获已提交 WAL 事务；数据库与 `.manifest.json` 均使用 0600 权限。若从 v0.2.24 升级，v0.2.25 首次启动会在凭据加密前自动创建 `pre-migration-*.db` 及清单。

## Candidate 验收

使用 Container Station 以 Candidate 标签创建/更新容器，完整保留原来的 `/data` 挂载、端口、环境变量、网络和设备映射。不要在此步骤更改生产设备以外的设置；本指南只提供操作命令，不会自动部署。

启动后检查：

```sh
docker logs --tail 200 subtitlehub
docker exec subtitlehub /usr/local/bin/subtitlehub admin backup --destination /data/backups/post-candidate-YYYYMMDD-HHMMSS.db
docker cp subtitlehub:/data/provider-keys.json /share/<secure-backup-location>/provider-keys.json
```

将 `provider-keys.json` 放在单独、受限访问的离线备份位置，并确保文件权限为 0600。该文件包含主密钥，不得上传公开仓库或与不可信数据库备份放在一起。随后通过 Web UI 验证管理员登录、Provider 凭据状态、搜索、下载、媒体扫描和任务记录。

## 回滚

停止 Candidate 容器。若回滚目标为 v0.2.24，必须使用 v0.2.25 首次升级时自动生成的明文 `pre-migration-*.db`，不能把已经加密的 post-upgrade 数据库直接交给 v0.2.24。

使用一个临时 v0.2.27 Candidate 容器挂载同一个 `/data` 卷执行离线恢复（示例假设旧容器已保留为 `subtitlehub-v024-backup`）：

```sh
docker run --rm --volumes-from subtitlehub-v024-backup --entrypoint /usr/local/bin/subtitlehub wstxwd007/subtitlehub:0.2.27-candidate.<full-commit-sha> admin restore --backup /data/backups/pre-migration-<timestamp>.db
```

恢复命令会校验清单、SQLite 完整性、状态版本、密钥版本和密文认证，并要求数据库进程锁空闲。恢复成功后，将旧容器恢复为原服务名称并启动 v0.2.24。该回滚回到升级前数据库状态，升级后的新任务和设置变更不会保留。

若回滚目标仍为 v0.2.25，则先恢复与备份清单匹配的 `provider-keys.json`，再执行 `admin restore`。密钥文件缺失或版本不匹配时，恢复会 fail closed。

不要仅复制正在写入的 SQLite 主文件；不要在应用运行时替换数据库；不要删除 `/data`。
