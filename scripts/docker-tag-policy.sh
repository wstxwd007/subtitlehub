#!/usr/bin/env bash
set -euo pipefail

event="${1:-}"
ref="${2:-}"
publish_latest=false
publish_version=false

if [[ "$event" == "push" ]]; then
  if [[ "$ref" == "refs/heads/main" || "$ref" == refs/tags/v* ]]; then
    publish_latest=true
  fi
  if [[ "$ref" == refs/tags/v* ]]; then
    publish_version=true
  fi
fi

printf 'publish_latest=%s\npublish_version=%s\n' "$publish_latest" "$publish_version"
