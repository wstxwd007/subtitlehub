# SubtitleHub

**自托管的影视字幕聚合、匹配与自动管理服务，专为 NAS / 家庭媒体库设计。**

SubtitleHub 扫描你挂载的电影、电视剧和动漫目录，识别已有外挂字幕及可选择的内嵌字幕，并聚合多个字幕来源搜索、匹配和保存中文字幕。媒体文件保留在你自己的存储中，配置、索引和任务记录保存在持久化数据目录。

- **Docker Hub:** https://hub.docker.com/r/wstxwd007/subtitlehub
- **Source code:** https://github.com/wstxwd007/subtitlehub
- **License:** MIT
- **Current image:** `wstxwd007/subtitlehub:0.2.24`
- **Platforms:** `linux/amd64`, `linux/arm64`
- **Web UI:** `http://NAS-IP:19036`（按下方端口映射）

## Features

- 聚合 SubHD、ASSRT、OpenSubtitles 等已配置字幕来源，支持并发搜索。
- 综合媒体身份、MovieHash、片源版本、字幕质量和来源信息排序候选；可查看匹配证据并手动选择。
- 支持电影、电视剧和动漫目录，识别常见季集命名及本地 NFO 元数据。
- 可检查已有外挂中文字幕；启用内嵌字幕检测后，也可识别 MKV/MP4 中可选择的字幕轨。
- 支持自动扫描、按策略自动下载、手动搜索下载、本地字幕上传和批量上传。
- 支持 SRT、ASS、SSA、VTT、SUB 等字幕格式，以及 ZIP、RAR、7z 归档处理和常见文本编码转换。
- SQLite 保存设置、任务历史、下载历史和媒体索引；升级镜像时保留 `/data` 即可。
- Web 管理界面适配桌面和移动设备。

## Quick start

先准备两个宿主机目录：一个用于持久化应用数据，另一个用于媒体库。将下面的 `/your/path/to/media` 替换为 NAS 上真实的媒体目录。

```bash
mkdir -p ./subtitlehub-data

docker run -d \
  --name subtitlehub \
  --restart unless-stopped \
  -p 19036:80 \
  -e TZ=Asia/Shanghai \
  -e PUID=1000 \
  -e PGID=1000 \
  -e UMASK=022 \
  -v ./subtitlehub-data:/data \
  -v /your/path/to/media:/media \
  wstxwd007/subtitlehub:latest
```

打开 `http://NAS-IP:19036`。首次进入“服务设置”，配置字幕来源，并从容器内的 `/media` 选择实际的电影、电视剧或动漫目录。

### Docker Compose

也可以使用仓库中的 [docker-compose.yml](https://github.com/wstxwd007/subtitlehub/blob/main/docker-compose.yml)。先修改媒体目录映射，再执行：

```bash
docker compose pull
docker compose up -d
```

## Configuration and storage

| Item | Default / container path | Description |
| --- | --- | --- |
| Web port | `19036:80` | Host port 19036 maps to the container's HTTP port 80; change the host side if needed |
| Persistent data | `/data` | SQLite database, settings, task/download history and cache; **keep this volume when upgrading** |
| Media library | `/media` | Read/browse mount point; select specific media roots in the UI |
| `TZ` | `Asia/Shanghai` | Container timezone |
| `PUID` / `PGID` | `1000` / `1000` | Runtime file ownership; set to IDs appropriate for your NAS |
| `UMASK` | `022` | Default file creation mask |

SubtitleHub needs write permission on media directories where downloaded or uploaded subtitles are saved beside videos. Do not mount your media library read-only if you expect subtitle files to be written.

## Updating

The `latest` tag follows successful stable version-tag releases only. Development builds on `main` publish the `main` and full-SHA tags and do not move `latest`. Documentation-only changes do not rebuild the image. To pull and recreate the container with the latest stable release:

```bash
docker compose pull
docker compose up -d
```

For a pinned release, use an explicit tag such as `wstxwd007/subtitlehub:0.2.24` instead of `latest`. Keep the same `/data` volume across upgrades. Back up that directory before major upgrades.

Available tags: https://hub.docker.com/r/wstxwd007/subtitlehub/tags

Updating this Overview only synchronizes the repository description; it does not rebuild or redeploy the container image. Application-source changes on `main` and version tags are handled by the Docker publishing workflow. Main-branch images remain a development channel; only an explicit stable `vX.Y.Z` release tag can move `latest`, after the required CI, security and runtime gates.

## Important security notes

- The administration UI/API is intended for a trusted home LAN and does not provide a login page by default.
- **Do not expose port 19036 directly to the public Internet.** For remote access, put it behind an HTTPS reverse proxy with authentication.
- Keep provider credentials in the application's local configuration; never put tokens or passwords in image tags, compose files committed to public repositories, or support requests.
- Only configure media directories that the container is authorized to read and write.

## Documentation

- [GitHub repository and full README](https://github.com/wstxwd007/subtitlehub)
- [Docker deployment and publishing notes](https://github.com/wstxwd007/subtitlehub/blob/main/docs/DOCKER_HUB.md)
- [API reference](https://github.com/wstxwd007/subtitlehub/blob/main/docs/API.md)
- [Architecture](https://github.com/wstxwd007/subtitlehub/blob/main/docs/ARCHITECTURE.md)
- [Issue tracker](https://github.com/wstxwd007/subtitlehub/issues)

## License

MIT
