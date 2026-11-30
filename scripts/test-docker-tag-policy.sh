#!/usr/bin/env bash
set -euo pipefail

assert_policy() {
  local event="$1"
  local ref="$2"
  local expected_latest="$3"
  local expected_version="$4"
  local expected actual
  expected="$(printf 'publish_latest=%s\npublish_version=%s' "$expected_latest" "$expected_version")"
  actual="$(bash scripts/docker-tag-policy.sh "$event" "$ref")"
  if [[ "$actual" != "$expected" ]]; then
    echo "Unexpected Docker tag policy for event=$event ref=$ref" >&2
    echo "Expected: $expected" >&2
    echo "Actual:   $actual" >&2
    exit 1
  fi
}

assert_policy push refs/heads/main true false
assert_policy push refs/tags/v0.2.25 true true
assert_policy workflow_dispatch refs/heads/main false false
assert_policy workflow_dispatch refs/tags/v0.2.25 false false
assert_policy push refs/heads/feature false false
assert_policy pull_request refs/heads/main false false

echo "Docker latest/version tag policy checks passed."
