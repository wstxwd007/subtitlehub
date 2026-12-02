#!/usr/bin/env bash
set -euo pipefail

repo_root="$(git rev-parse --show-toplevel)"
temporary="$(mktemp -d)"
trap 'rm -rf "$temporary"' EXIT

fixture="$repo_root/internal/app/testdata/v0.2.24-state.json"
database="$temporary/data/subtitlehub.db"
CGO_ENABLED=1 go run "$repo_root/scripts/create-rollback-db" --db "$database" --fixture "$fixture"

git fetch --quiet origin refs/tags/v0.2.24:refs/tags/v0.2.24
mkdir -p "$temporary/v024"
git archive refs/tags/v0.2.24 | tar -x -C "$temporary/v024"
mkdir -p "$temporary/v024/cmd/rollback-check"
cat > "$temporary/v024/cmd/rollback-check/main.go" <<'GO'
package main

import (
	"io"
	"log/slog"
	"os"

	"github.com/wstxwd007/subtitlehub/internal/app"
)

func main() {
	if len(os.Args) != 2 { panic("usage: rollback-check <data-dir>") }
	application, err := app.Open(os.Args[1], slog.New(slog.NewTextHandler(io.Discard,nil)))
	if err != nil { panic(err) }
	defer application.Close()
	providers := application.Configuration().Providers
	if providers.ASSRT.Token != "v024-fixture-assrt-token" ||
		providers.SubHD.Cookie != "v024-fixture-subhd-cookie" ||
		providers.OpenSubtitles.APIKey != "v024-fixture-opensubtitles-api-key" ||
		providers.OpenSubtitles.Username != "v024-fixture-user" ||
		providers.Custom[0].Token != "v024-fixture-custom-token" ||
		providers.Custom[0].Username != "v024-fixture-custom-user" {
		panic("v0.2.24 did not read the restored legacy Provider credentials")
	}
}
GO

(
  cd "$temporary/v024"
  CGO_ENABLED=1 go run ./cmd/rollback-check "$temporary/data"
)
echo "v0.2.24 rollback compatibility check passed."
