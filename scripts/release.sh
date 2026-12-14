#!/usr/bin/env bash
# Thin wrapper: builds the release binaries through GoReleaser.
# All build settings (CGO_ENABLED=0, -s -w, version stamping, targets) live in .goreleaser.yaml.
#
# Usage:
#   scripts/release.sh            # full release: needs a git tag and a clean tree
#   scripts/release.sh --snapshot # local build of all four targets, no tag needed
set -euo pipefail

if ! command -v goreleaser >/dev/null 2>&1; then
  echo "release.sh: goreleaser is not on PATH" >&2
  echo "fix: go install github.com/goreleaser/goreleaser/v2@latest  (then make sure \$(go env GOPATH)/bin is on PATH)" >&2
  exit 1
fi

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

case "${1:-}" in
  "")
    exec goreleaser release --clean
    ;;
  --snapshot)
    exec goreleaser release --snapshot --clean
    ;;
  *)
    echo "release.sh: unknown argument: $1" >&2
    echo "usage: scripts/release.sh [--snapshot]" >&2
    exit 2
    ;;
esac
