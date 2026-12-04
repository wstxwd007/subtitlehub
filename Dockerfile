# syntax=docker/dockerfile:1.7

ARG NODE_IMAGE=node:24-alpine@sha256:50c8e8ca1d27439048670df5883f32d57cf81cff6233222c893fd0d9884cbd81
ARG GO_IMAGE=golang:1.26-alpine@sha256:30b1e546a9c7fa3b747c2bdba3a0c7bdf3a02ebb4c5b8405d2f948d7e8aac4ec
ARG APP_VERSION=0.2.27
ARG RUNTIME_IMAGE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

FROM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run check && npm test
ARG APP_VERSION
ENV VITE_APP_VERSION=${APP_VERSION}
RUN npm run build

FROM ${GO_IMAGE} AS go-builder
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
ARG APP_VERSION
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath \
      -ldflags="-s -w -X main.version=${APP_VERSION}" \
      -o /out/subtitlehub ./cmd/subtitlehub

FROM ${RUNTIME_IMAGE}
RUN apk upgrade --no-cache && \
    apk add --no-cache \
      "busybox>=1.37.0-r32" \
      "busybox-binsh>=1.37.0-r32" \
      "ssl_client>=1.37.0-r32" \
      "libcrypto3>=3.5.10-r0" \
      "libssl3>=3.5.10-r0" \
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
ARG APP_VERSION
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
