#!/bin/sh
set -eu

listen=${SUBTITLEHUB_LISTEN:-:80}
port=${listen##*:}

case "$port" in
  ''|*[!0-9]*)
    echo "invalid SUBTITLEHUB_LISTEN: $listen" >&2
    exit 1
    ;;
esac

exec wget -q --spider "http://127.0.0.1:${port}/healthz"
