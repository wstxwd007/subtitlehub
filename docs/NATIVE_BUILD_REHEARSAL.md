# v0.2.27 原生双架构构建工程

此分支只用于独立验收。工作流仅监听 `ci/v0.2.27-native-build` 的 push，使用只读仓库权限和短期 Actions 附件。镜像传输仅发生在 Runner 的环回注册表。现行发布仍由 `docker-publish.yml` 执行，普通 Dockerfile 可独立构建前端并保留既有发布门禁。

## 身份链

1. 从事件提交检出，计算 Tree 和完整 SHA 绑定的 Candidate 版本。Node 24 在单一作业执行依赖审核、单测、检查及一次生产构建。前端归档记录 Commit、Tree、版本、lockfile、工具版本和归档 SHA256。
2. 两个 Runner 同时校验 Git、前端归档、`uname`、Runner 架构和 Docker Server 架构。使用固定基础镜像、与正式 Dockerfile 相同的 CGO/SQLite 测试与 vet，以及隔离的构建缓存。Named context 只接收经过该工作流核验的静态资源。
3. 每架构输出一个 OCI 归档。验证实际 blob、manifest、config、SBOM 和 provenance 的 digest 与关联。使用 `skopeo --preserve-digests` 传入环回注册表，仅按精确 manifest digest 加载、扫描并启动。烟测覆盖认证、CSRF、配置持久化、重启与注销。
4. 演练作业核对本次 Run 的附件 ID、SHA、Tree、尝试次数、归档校验和及验证新鲜度。两架构扫描和烟测证据绑定各自 manifest digest 后才合成一个本地 OCI index。索引含两个业务 manifest 及其 attestations。演练不重建镜像，不更新公共标签。

## 验收与回退

公开仓库的 `ubuntu-24.04` 与 `ubuntu-24.04-arm` 标准 Runner 标签可用。实际运行仍需维护者授权推送实验分支，并使用两个 Runner 的真实日志记录 `uname`、架构、冷/热构建耗时、扫描、烟测、上传及总时长。队列时长单列。 [GitHub Runner 文档](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#standard-github-hosted-runners-for-public-repositories)

先在此分支运行 `python3 scripts/test-native-oci.py`，覆盖可合成的模拟 OCI、缺少 ARM64、过期证明、错误身份及扫描烟测缺失。此测试不代表真实镜像验证。若原生工作流失败，保留失败证据，放弃该次演练，继续用现行 Candidate 与正式 Docker 流程。没有自动 QEMU 回退。

任何正式启用都需要单独批准。合并后的发布 SHA 必须重新生成并校验证据，也要验证最终 registry manifest digest 与已扫描和启动的 manifest 一致。实验作业不会执行正式 promotion，也没有 registry 写权限。冷/热性能、实机和正式 promotion 在真实运行前保持待验。
