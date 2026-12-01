#!/usr/bin/env bash
set -euo pipefail

assert_policy() {
  local event="$1"
  local ref="$2"
  local expected_latest="$3"
  local expected_version="$4"
  local expected_tag_ref="$5"
  local expected actual
  expected="$(printf 'publish_latest=%s\npublish_version=%s\npublish_tag_ref=%s' "$expected_latest" "$expected_version" "$expected_tag_ref")"
  actual="$(bash scripts/docker-tag-policy.sh "$event" "$ref")"
  if [[ "$actual" != "$expected" ]]; then
    echo "Unexpected Docker tag policy for event=$event ref=$ref" >&2
    echo "Expected: $expected" >&2
    echo "Actual:   $actual" >&2
    exit 1
  fi
}

assert_policy push refs/heads/main false false false
assert_policy push refs/tags/v0.2.25 true true true
assert_policy push refs/tags/v0.2.25-rc1 false false true
assert_policy push refs/tags/candidate-0123456789abcdef0123456789abcdef01234567 false false true
assert_policy push refs/tags/candidate-0123456 false false false
assert_policy push refs/tags/candidate-not-a-commit false false false
assert_policy push refs/tags/candidate-abc123 false false false
assert_policy workflow_dispatch refs/heads/main false false false
assert_policy workflow_dispatch refs/tags/v0.2.25 false false false
assert_policy push refs/heads/feature false false false
assert_policy pull_request refs/heads/main false false false

echo "Docker latest/version tag policy checks passed."
