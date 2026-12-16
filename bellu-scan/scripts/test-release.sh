#!/bin/sh
# Tests the checksum half of scripts/release.sh without building: a good set verifies,
# a changed archive, a missing archive and an unlisted archive each fail.
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
R="$ROOT/scripts/release.sh"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/bellu-scan-release-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM
fail() { echo "FAIL: $*" >&2; exit 1; }
expect_fail() { if "$@" >/dev/null 2>&1; then fail "expected failure: $*"; fi; }

printf a >"$tmp/bellu-scan-1.0.0-x86_64-unknown-linux-gnu.tar.gz"
printf b >"$tmp/bellu-scan-1.0.0-x86_64-pc-windows-msvc.zip"
sh "$R" checksums "$tmp" >/dev/null
[ "$(wc -l <"$tmp/SHA256SUMS")" -eq 2 ] || fail "SHA256SUMS should list two archives"
sort -c -k2 "$tmp/SHA256SUMS" 2>/dev/null || fail "SHA256SUMS is not sorted by name"
sh "$R" verify "$tmp" >/dev/null || fail "good set must verify"

# Same input, same output.
cp "$tmp/SHA256SUMS" "$tmp/first"
sh "$R" checksums "$tmp" >/dev/null
cmp -s "$tmp/first" "$tmp/SHA256SUMS" || fail "checksums are not deterministic"

printf c >>"$tmp/bellu-scan-1.0.0-x86_64-pc-windows-msvc.zip"
expect_fail sh "$R" verify "$tmp"
sh "$R" checksums "$tmp" >/dev/null
printf d >"$tmp/bellu-scan-1.0.0-aarch64-apple-darwin.tar.gz"
expect_fail sh "$R" verify "$tmp"
sh "$R" checksums "$tmp" >/dev/null
rm "$tmp/bellu-scan-1.0.0-aarch64-apple-darwin.tar.gz"
expect_fail sh "$R" verify "$tmp"
expect_fail sh "$R" package riscv64-unknown-linux-gnu "$tmp"
expect_fail sh "$R" checksums "$tmp/missing"
[ "$(sh "$R" targets | wc -l)" -eq 5 ] || fail "five targets expected"
echo "release script tests passed"
