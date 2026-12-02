#!/usr/bin/env bash
# Validate the actual metadata-action tag list, not just the intended policy.
set -euo pipefail

event="${1:?event required}"
ref="${2:?ref required}"
sha="${3:?source SHA required}"
sha_tag="${4:?SHA tag required}"
version="${5:?version required}"
image="wstxwd007/subtitlehub"

fail() { echo "Docker tag policy violation: $*" >&2; exit 1; }
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || fail "invalid source SHA"
[[ "$sha_tag" == "sha-$sha" || "$sha_tag" == "sha-$sha-$version" ]] || fail "invalid SHA tag"
policy="$(bash "$(dirname "$0")/docker-tag-policy.sh" "$event" "$ref")"
allow_latest=false
allow_version=false
while IFS='=' read -r key value; do
  case "$key" in
    publish_latest) allow_latest="$value" ;;
    publish_version) allow_version="$value" ;;
  esac
done <<<"$policy"

candidate=false
if [[ "$ref" == refs/tags/candidate-* ]]; then
  candidate=true
  [[ "$ref" == "refs/tags/candidate-$sha" ]] || fail "candidate ref does not match source SHA"
  [[ "$version" =~ ^[0-9]+[.][0-9]+[.][0-9]+-candidate[.]${sha}$ ]] || fail "invalid candidate version"
  [[ "$sha_tag" == "sha-$sha-$version" ]] || fail "invalid candidate SHA tag"
fi

seen_sha=false
seen_ref=false
seen_version=false
while IFS= read -r full || [[ -n "$full" ]]; do
  [[ -n "$full" ]] || continue
  [[ "$full" == "$image:"* ]] || fail "unexpected repository: $full"
  tag="${full#"$image:"}"
  [[ "$tag" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]] || fail "invalid tag: $tag"
  if [[ "$tag" == latest && "$allow_latest" != true ]]; then
    fail "latest is forbidden for $event $ref"
  fi
  if [[ "$tag" =~ ^v?[0-9]+([.][0-9]+){0,2}$ && "$allow_version" != true ]]; then
    fail "stable version alias is forbidden for $event $ref: $tag"
  fi
  if [[ "$candidate" == true ]]; then
    case "$tag" in
      "$sha_tag") ;;
      "candidate-$sha") [[ "$event" == push ]] || fail "candidate ref alias requires push"; seen_ref=true ;;
      "$version") seen_version=true ;;
      *) fail "unexpected candidate tag: $tag" ;;
    esac
  fi
  if [[ "$tag" == "$sha_tag" ]]; then seen_sha=true; fi
done
[[ "$seen_sha" == true ]] || fail "missing source SHA tag"
if [[ "$candidate" == true && "$event" == push ]]; then
  [[ "$seen_ref" == true && "$seen_version" == true ]] || fail "missing candidate aliases"
fi
echo "Generated Docker tag list passed policy validation."
