#!/usr/bin/env bash
# Regenerate the terminal UI parity fixtures from the web code and fail if they differ from the committed files.
# Usage: scripts/tui-fixtures-check.sh [--write]   (--write regenerates in place and exits 0)
# Needs `pnpm install` in web/ first. Exit codes: 0 up to date, 1 drift or generator failure.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root/web"

if [ "${1:-}" = "--write" ]; then
  pnpm --filter @bellucode/app run tui-fixtures
  exit 0
fi

# Generator-side check: compares generated content with the committed files in memory.
pnpm --filter @bellucode/app run tui-fixtures -- --check

# Git-side check: no uncommitted drift or untracked fixture files either.
cd "$root"
if [ -n "$(git status --porcelain -- internal/tui/fixtures 2>/dev/null)" ] && [ "${CI:-}" = "true" ]; then
  echo "tui-fixtures: internal/tui/fixtures has uncommitted changes" >&2
  git status --short -- internal/tui/fixtures >&2
  exit 1
fi
