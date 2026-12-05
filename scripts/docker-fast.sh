#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
project_root=$(CDPATH= cd -- "$script_dir/.." && pwd)

app_version=${APP_VERSION:-$(sh "$project_root/scripts/release-version.sh")}
if [ "${IMAGE+x}" = x ]; then
  image=$IMAGE
  latest_image=${LATEST_IMAGE:-}
else
  image=wstxwd007/subtitlehub:${app_version}
  latest_image=${LATEST_IMAGE:-wstxwd007/subtitlehub:latest}
fi
builder_image=${BUILDER_IMAGE:-wstxwd007/subtitlehub-builder:node24-go1.26-v1}
docker_command=${DOCKER:-docker}
build_dir=$project_root/.build
runtime_dir=$build_dir/runtime
build_completed=0

cleanup() {
  status=$?
  cleanup_failed=0
  trap - EXIT HUP INT TERM

  rm -rf "$build_dir" \
    "$project_root/web/node_modules" \
    "$project_root/web/.svelte-kit" || cleanup_failed=1

  if [ "$cleanup_failed" -ne 0 ]; then
    echo "Fast image build cleanup failed." >&2
    status=1
  elif [ "$status" -eq 0 ] && [ "$build_completed" -eq 1 ]; then
    echo "Fast image build completed: $image"
  fi
  exit "$status"
}

trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

echo "Fast image build assumes make verify has already passed for this source revision."

if ! command -v "$docker_command" >/dev/null 2>&1; then
  echo "Docker command not found: $docker_command" >&2
  exit 1
fi

for required in Dockerfile.fast go.mod web/package-lock.json scripts/entrypoint.sh scripts/healthcheck.sh; do
  if [ ! -f "$project_root/$required" ]; then
    echo "Required fast-build file is missing: $required" >&2
    exit 1
  fi
done

rm -rf "$build_dir"
mkdir -p "$build_dir/npm-cache" "$build_dir/go-cache"

"$docker_command" run --rm --network=host \
  -e APP_VERSION="$app_version" \
  -v "$project_root:/work" \
  -w /work \
  "$builder_image" \
  sh -ec 'export PATH="/usr/local/go/bin:$PATH"
    cd /work/web
    npm ci --cache /work/.build/npm-cache --no-audit --no-fund
    VITE_APP_VERSION="$APP_VERSION" npm run build
    cd /work
    CGO_ENABLED=1 GOCACHE=/work/.build/go-cache go build -trimpath \
      -ldflags="-s -w -X main.version=$APP_VERSION" \
      -o /work/.build/subtitlehub ./cmd/subtitlehub'

if [ ! -x "$build_dir/subtitlehub" ]; then
  echo "Fast production binary was not created." >&2
  exit 1
fi

mkdir -p "$runtime_dir"
cp "$project_root/Dockerfile.fast" "$runtime_dir/Dockerfile.fast"
cp "$project_root/scripts/entrypoint.sh" "$runtime_dir/entrypoint.sh"
cp "$project_root/scripts/healthcheck.sh" "$runtime_dir/healthcheck.sh"
cp "$build_dir/subtitlehub" "$runtime_dir/subtitlehub"

if [ -n "$latest_image" ]; then
  DOCKER_BUILDKIT=0 "$docker_command" build --network=host \
    -f "$runtime_dir/Dockerfile.fast" \
    --build-arg APP_VERSION="$app_version" \
    -t "$image" -t "$latest_image" "$runtime_dir"
else
  DOCKER_BUILDKIT=0 "$docker_command" build --network=host \
    -f "$runtime_dir/Dockerfile.fast" \
    --build-arg APP_VERSION="$app_version" \
    -t "$image" "$runtime_dir"
fi

image_version=$("$docker_command" image inspect \
  --format '{{ index .Config.Labels "org.opencontainers.image.version" }}' \
  "$image")
if [ "$image_version" != "$app_version" ]; then
  echo "Fast image version label mismatch: got $image_version, want $app_version" >&2
  exit 1
fi

build_completed=1
