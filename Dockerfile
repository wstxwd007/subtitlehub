# syntax=docker/dockerfile:1.7

ARG NODE_VERSION=24
ARG GO_VERSION=1.26

FROM node:${NODE_VERSION}-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run check && npm test
ARG APP_VERSION=0.2.25
ENV VITE_APP_VERSION=${APP_VERSION}
RUN npm run build

FROM golang:${GO_VERSION}-alpine AS go-builder
RUN apk add --no-cache build-base sqlite-dev
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
# internal/webui/dist is excluded from the build context. The embedded bundle
# below therefore comes only from this build's verified frontend stage.
COPY --from=web-builder /src/internal/webui/dist ./internal/webui/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go test ./...
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go vet ./...
ARG APP_VERSION=0.2.25
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath \
      -ldflags="-s -w -X main.version=${APP_VERSION}" \
      -o /out/subtitlehub ./cmd/subtitlehub

FROM alpine:3.24
RUN apk add --no-cache \
      7zip \
      ca-certificates \
      ffmpeg \
      musl-utils \
      sqlite-libs \
      su-exec \
      tzdata \
      uchardet && \
    addgroup -S subtitlehub && adduser -S -D -H -G subtitlehub subtitlehub
COPY scripts/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY scripts/healthcheck.sh /usr/local/bin/healthcheck.sh
RUN chmod 0755 /usr/local/bin/entrypoint.sh /usr/local/bin/healthcheck.sh
COPY --from=go-builder /out/subtitlehub /usr/local/bin/subtitlehub
ARG APP_VERSION=0.2.25
LABEL org.opencontainers.image.title="SubtitleHub" \
      org.opencontainers.image.version="${APP_VERSION}"
ENV TZ=Asia/Shanghai \
    PUID=1000 \
    PGID=1000 \
    UMASK=022 \
    SUBTITLEHUB_DATA_DIR=/data \
    SUBTITLEHUB_LISTEN=:80
VOLUME ["/data", "/media"]
EXPOSE 80
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD ["/usr/local/bin/healthcheck.sh"]
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
