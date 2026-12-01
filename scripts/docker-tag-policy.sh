#!/usr/bin/env bash
set -euo pipefail

event="${1:-}"
ref="${2:-}"
publish_latest=false
publish_version=false
publish_tag_ref=false

if [[ "$event" == "push" ]]; then
  if [[ "$ref" == "refs/heads/main" ]]; then
    publish_latest=true
  elif [[ "$ref" =~ ^refs/tags/v[0-9]+[.][0-9]+[.][0-9]+$ ]]; then
    publish_latest=true
    publish_version=true
    publish_tag_ref=true
  elif [[ "$ref" == refs/tags/v* || "$ref" == refs/tags/candidate-* ]]; then
    # Pre-release and immutable candidate tags keep their exact ref tag but
    # never move latest or create stable semver aliases.
    publish_tag_ref=true
  fi
fi

printf 'publish_latest=%s\npublish_version=%s\npublish_tag_ref=%s\n' "$publish_latest" "$publish_version" "$publish_tag_ref"
