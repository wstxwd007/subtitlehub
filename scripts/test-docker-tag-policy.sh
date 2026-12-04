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

base=$(sh scripts/release-version.sh)
minor=${base%.*}
assert_policy push refs/heads/main false false false
assert_policy push refs/tags/v$base true true true
assert_policy push refs/tags/v$base-rc1 false false true
assert_policy push refs/tags/candidate-0123456789abcdef0123456789abcdef01234567 false false true
assert_policy push refs/tags/candidate-0123456 false false false
assert_policy push refs/tags/candidate-not-a-commit false false false
assert_policy push refs/tags/candidate-abc123 false false false
assert_policy workflow_dispatch refs/heads/main false false false
assert_policy workflow_dispatch refs/tags/v$base false false false
assert_policy push refs/heads/feature false false false
assert_policy pull_request refs/heads/main false false false

echo "Docker latest/version tag policy checks passed."

# Regression: metadata-action's automatic latest must not bypass the policy.
sha=0123456789abcdef0123456789abcdef01234567
image=wstxwd007/subtitlehub
version="$base-candidate.$sha"
sha_tag="sha-$sha-$version"
ref="refs/tags/candidate-$sha"
valid="$(printf '%s\n' "$image:candidate-$sha" "$image:$version" "$image:$sha_tag")"
validate() {
  bash scripts/validate-docker-publish-tags.sh push "$ref" "$sha" "$sha_tag" "$version"
}
validate <<<"$valid"
for forbidden in latest "$base" "v$base" "$minor" main candidate-wrong; do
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

stable="$base"
stable_sha="sha-$sha-$stable"
printf '%s\n' "$image:v$stable" "$image:$stable" "$image:$minor" "$image:latest" "$image:$stable_sha" |
  bash scripts/validate-docker-publish-tags.sh push "refs/tags/v$stable" "$sha" "$stable_sha" "$stable"
for event_ref in "push refs/heads/main" "workflow_dispatch refs/heads/main" "push refs/tags/v$base-rc1"; do
  read -r event other_ref <<<"$event_ref"
  if printf '%s\n' "$image:sha-$sha" "$image:latest" |
    bash scripts/validate-docker-publish-tags.sh "$event" "$other_ref" "$sha" "sha-$sha" "$stable"; then
    echo "Unexpected latest acceptance for $event_ref" >&2
    exit 1
  fi
done
echo "Generated tag list regression checks passed."

# Version sources and manual Candidate pinning must stay in sync.
for dockerfile in Dockerfile Dockerfile.fast; do
  test "$(awk -F= '/^ARG APP_VERSION=/{print $2}' "$dockerfile")" = "$base"
done
node --input-type=module - "$base" <<'NODE'
import { readFileSync } from 'node:fs';
const base = process.argv[2];
for (const file of ['web/package.json', 'web/package-lock.json']) {
  const { version, packages } = JSON.parse(readFileSync(file, 'utf8'));
  if (version !== base || (packages && packages[''].version !== base)) throw Error(file + ': version drift');
}
NODE

test "$(sh scripts/release-version.sh candidate "$sha")" = "$version"
test "$(sh scripts/release-version.sh pr "$sha")" = "$base-pr.$sha"
test "$(sh scripts/release-version.sh publish "$ref" "$sha")" = "$(printf 'value=%s\nsha_tag=%s' "$version" "$sha_tag")"
test "$(sh scripts/release-version.sh publish refs/heads/main "$sha")" = "$(printf 'value=%s\nsha_tag=%s' "$base-dev.${sha::7}" "sha-$sha")"
test "$(sh scripts/release-version.sh publish refs/tags/v0.2.26 "$sha")" = "$(printf 'value=0.2.26\nsha_tag=sha-%s-0.2.26' "$sha")"
test "$(sh scripts/release-version.sh publish "refs/tags/v$base-rc1" "$sha")" = "$(printf 'value=%s\nsha_tag=%s' "$base-rc1" "sha-$sha-$base-rc1")"
if sh scripts/release-version.sh publish "$ref" ffffffffffffffffffffffffffffffffffffffff; then
  echo 'Mismatched Candidate source SHA was accepted' >&2
  exit 1
fi
if sh scripts/release-version.sh candidate "${sha::7}"; then
  echo 'Short Candidate source SHA was accepted' >&2
  exit 1
fi
echo 'Unified release version checks passed.'
