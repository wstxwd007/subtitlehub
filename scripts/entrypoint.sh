#!/bin/sh
set -eu

case "${PUID:-1000}:${PGID:-1000}" in
  *[!0-9:]*|:|*:|:*)
    echo "[subtitlehub] PUID and PGID must be numeric" >&2
    exit 1
    ;;
esac

umask "${UMASK:-022}"
mkdir -p /data/cache /data/downloads

if [ "${PUID:-1000}" = "0" ]; then
  exec /usr/local/bin/subtitlehub
fi

group_name="$(getent group "${PGID:-1000}" 2>/dev/null | cut -d: -f1 || true)"
if [ -z "$group_name" ]; then
  group_name="subtitlehub-runtime"
  addgroup -g "${PGID:-1000}" "$group_name"
fi

user_name="$(getent passwd "${PUID:-1000}" 2>/dev/null | cut -d: -f1 || true)"
if [ -z "$user_name" ]; then
  user_name="subtitlehub-runtime"
  adduser -D -H -u "${PUID:-1000}" -G "$group_name" "$user_name"
fi

chown -R "${PUID:-1000}:${PGID:-1000}" /data
exec su-exec "${PUID:-1000}:${PGID:-1000}" /usr/local/bin/subtitlehub
