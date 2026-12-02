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

# Regression: metadata-action's automatic latest must not bypass the policy.
sha=0123456789abcdef0123456789abcdef01234567
image=wstxwd007/subtitlehub
version="0.2.25-candidate.$sha"
sha_tag="sha-$sha-$version"
ref="refs/tags/candidate-$sha"
valid="$(printf '%s\n' "$image:candidate-$sha" "$image:$version" "$image:$sha_tag")"
validate() {
  bash scripts/validate-docker-publish-tags.sh push "$ref" "$sha" "$sha_tag" "$version"
}
validate <<<"$valid"
for forbidden in latest 0.2.25 v0.2.25 0.2 main candidate-wrong; do
  if validate <<<"$valid"$'\n'"$image:$forbidden"; then
    echo "Unexpected candidate acceptance: $forbidden" >&2
    exit 1
  fi
done
if validate <<<"$image:$sha_tag"; then
  echo "Missing candidate aliases were accepted" >&2
  exit 1
fi
if validate <<<"$valid"$'\n'"other/subtitlehub:latest"; then
  echo "Unexpected repository was accepted" >&2
  exit 1
fi

stable="0.2.25"
stable_sha="sha-$sha-$stable"
printf '%s\n' "$image:v$stable" "$image:$stable" "$image:0.2" "$image:latest" "$image:$stable_sha" |
  bash scripts/validate-docker-publish-tags.sh push "refs/tags/v$stable" "$sha" "$stable_sha" "$stable"
for event_ref in "push refs/heads/main" "workflow_dispatch refs/heads/main" "push refs/tags/v0.2.25-rc1"; do
  read -r event other_ref <<<"$event_ref"
  if printf '%s\n' "$image:sha-$sha" "$image:latest" |
    bash scripts/validate-docker-publish-tags.sh "$event" "$other_ref" "$sha" "sha-$sha" "$stable"; then
    echo "Unexpected latest acceptance for $event_ref" >&2
    exit 1
  fi
done
echo "Generated tag list regression checks passed."
