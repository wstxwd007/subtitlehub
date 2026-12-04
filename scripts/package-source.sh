#!/bin/sh
set -eu

project_root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
version=${VERSION:-$(sh "$project_root/scripts/release-version.sh")}
output=${1:-"$project_root/../SubtitleHub-v${version}-source.zip"}

if [ -e "$output" ]; then
  echo "refusing to overwrite existing archive: $output" >&2
  exit 1
fi

for required in Dockerfile Dockerfile.fast go.mod cmd/subtitlehub/VERSION cmd/subtitlehub/main.go internal/webui/embed.go web/package-lock.json scripts/docker-fast.sh scripts/healthcheck.sh; do
  if [ ! -f "$project_root/$required" ]; then
    echo "required source file is missing: $required" >&2
    exit 1
  fi
done

package_temp=$(mktemp -d "${TMPDIR:-/tmp}/subtitlehub-source.XXXXXX")
trap 'rm -rf "$package_temp"' EXIT HUP INT TERM
file_list="$package_temp/files.txt"

cd "$project_root"
find . -type f \
  ! -path './.git/*' \
  ! -path './.build/*' \
  ! -path './web/node_modules/*' \
  ! -path './web/.svelte-kit/*' \
  ! -path './data/*' \
  ! -path './media/*' \
  ! -path './subtitlehub' \
  ! -name '*.db' \
  ! -name '*.db-shm' \
  ! -name '*.db-wal' \
  ! -name '*.log' \
  ! -name '*.zip' \
  -print | sed 's#^\./##' | LC_ALL=C sort > "$file_list"

if ! grep -qx 'cmd/subtitlehub/main.go' "$file_list"; then
  echo "package validation failed: cmd/subtitlehub/main.go is not in the archive list" >&2
  exit 1
fi
if grep -q '^\.build/' "$file_list"; then
  echo "package validation failed: .build is in the archive list" >&2
  exit 1
fi

zip -q "$package_temp/archive.zip" -@ < "$file_list"
unzip -tq "$package_temp/archive.zip"
mv "$package_temp/archive.zip" "$output"
size=$(wc -c < "$output" | tr -d '[:space:]')
checksum=$(sha256sum "$output" | awk '{print $1}')
printf 'file: %s\nsize: %s bytes\nsha256: %s\n' "$output" "$size" "$checksum"
