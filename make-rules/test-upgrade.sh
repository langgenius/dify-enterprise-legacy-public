#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/env.sh"

# Select the latest stable patch in each legacy line, the latest GA tag, and the
# post-#923 pre-Atlas main commit so CI covers upgrades from both GA releases
# and dev/staging/UAT databases initialized on main after #923.
# CI checkout fetches all tags. The selected source and immutable SHA are logged.
sources=${UPGRADE_SOURCES:-}
if [[ -z $sources ]]; then
  sources=$(
    {
      for line in 0.16 0.20 ''; do
        tags=$(git -C "$PROJECT_ROOT" tag --sort=-version:refname |
          awk -v line="$line" '/^[0-9]+\.[0-9]+\.[0-9]+$/ { if (line == "" || index($0, line ".") == 1) print }')
        [[ -n $tags ]] || { echo "Missing stable release tags for $line" >&2; exit 1; }
        head -n 1 <<< "$tags"
      done
      echo "89bc98644"
    } | awk '!seen[$0]++'
  )
  [[ $(wc -w <<< "$sources") -ge 2 ]] || { echo 'Missing legacy release tags' >&2; exit 1; }
fi
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
for source in $sources; do
  sha=$(git -C "$PROJECT_ROOT" rev-parse "$source^{commit}")
  echo "Historical Enterprise/audit source: $source ($sha)"
  tree="$scratch/$sha"
  mkdir -p "$tree"
  git -C "$PROJECT_ROOT" archive "$sha" | tar -x -C "$tree"
  module="$tree"
  [[ ! -f $tree/server/go.mod ]] || module="$tree/server"
  mkdir -p "$module/cmd/enterprise-migration-legacy"
  cp "$ENTERPRISE_ROOT/test/upgrade/legacy/"* "$module/cmd/enterprise-migration-legacy/"
  # key is reserved in MySQL. Keep one fixture, with dialect-specific quoting.
  # The legacy command substitutes the token at runtime.
  (cd "$module" && go build -o "$tree/legacy" ./cmd/enterprise-migration-legacy)
  export ENTERPRISE_UPGRADE_LEGACY_BINARY="$tree/legacy" ENTERPRISE_UPGRADE_SOURCE="$source@$sha"
  if [[ -n ${ENTERPRISE_TEST_DB_ADMIN_DSN:-} ]]; then
    if [[ -n ${UPGRADE_JUNIT_DIR:-} ]]; then
      mkdir -p "$UPGRADE_JUNIT_DIR"
      (cd "$ENTERPRISE_ROOT" && DB_TEST_REQUIRED=1 gotestsum --junitfile "$UPGRADE_JUNIT_DIR/$source.xml" -- -tags=integration -count=1 -v ./test/upgrade)
    else
      (cd "$ENTERPRISE_ROOT" && DB_TEST_REQUIRED=1 go test -tags=integration -count=1 -v ./test/upgrade)
    fi
  else
    PACKAGES=./test/upgrade bash "$PROJECT_ROOT/make-rules/test-integration.sh"
  fi
done
