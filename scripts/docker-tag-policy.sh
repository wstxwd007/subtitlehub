#!/usr/bin/env bash
set -euo pipefail

event="${1:-}"
ref="${2:-}"
publish_latest=false
publish_version=false
publish_tag_ref=false

if [[ "$event" == "push" ]]; then
  if [[ "$ref" == "refs/heads/main" ]]; then
    # Main is a development channel; do not move the stable latest alias.
    publish_latest=false
  elif [[ "$ref" =~ ^refs/tags/v[0-9]+[.][0-9]+[.][0-9]+$ ]]; then
    publish_latest=true
    publish_version=true
    publish_tag_ref=true
  elif [[ "$ref" == refs/tags/v* ]]; then
    # Pre-release tags keep their exact ref tag but never move latest or
    # create stable semver aliases.
    publish_tag_ref=true
  elif [[ "$ref" =~ ^refs/tags/candidate-[0-9a-f]{40}$ ]]; then
    # Candidate tags are bound to the full source commit and checked for
    # prior existence by the publishing workflow before any push.
    publish_tag_ref=true
  fi
fi

printf 'publish_latest=%s\npublish_version=%s\npublish_tag_ref=%s\n' "$publish_latest" "$publish_version" "$publish_tag_ref"
