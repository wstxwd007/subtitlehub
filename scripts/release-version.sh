#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
version=$(tr -d '\r' < "$root/cmd/subtitlehub/VERSION")
fail() { echo "$1" >&2; exit 1; }
case "$version" in *[!0-9.]*) fail 'Invalid source version' ;; esac
printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' || fail 'Invalid source version'

require_sha() {
  [ "${#1}" -eq 40 ] || fail 'Expected a full lowercase source SHA'
  case "$1" in *[!0-9a-f]*) fail 'Expected a full lowercase source SHA' ;; esac
}

case "${1:-base}" in
  base) printf '%s\n' "$version" ;;
  candidate|pr)
    sha=${2:-}
    require_sha "$sha"
    printf '%s-%s.%s\n' "$version" "$1" "$sha"
    ;;
  publish)
    ref=${2:-}
    sha=${3:-}
    require_sha "$sha"
    case "$ref" in
      refs/tags/candidate-*)
        [ "$ref" = "refs/tags/candidate-$sha" ] || fail 'Candidate tag must match the exact source commit'
        resolved="$version-candidate.$sha"
        ;;
      refs/tags/v*)
        resolved=${ref#refs/tags/v}
        case "$resolved" in *[!0-9A-Za-z.-]*) fail 'Invalid version tag' ;; esac
        printf '%s\n' "$resolved" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9][A-Za-z0-9.-]*)?$' || fail 'Invalid version tag'
        ;;
      refs/heads/*) resolved="$version-dev.$(printf '%.7s' "$sha")" ;;
      *) fail 'Expected a branch or version tag ref' ;;
    esac
    case "$ref" in
      refs/tags/*) sha_tag="sha-$sha-$resolved" ;;
      *) sha_tag="sha-$sha" ;;
    esac
    printf 'value=%s\nsha_tag=%s\n' "$resolved" "$sha_tag"
    ;;
  *) fail 'Expected base, candidate, pr, or publish' ;;
esac
