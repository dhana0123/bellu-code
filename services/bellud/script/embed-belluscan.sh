#!/usr/bin/env bash
# Stages a released bellu-scan binary for a bellud build with the belluscan_embed tag
# (Requirements 40.6, 42.5, 42.6). bellud uses only the built binary, never bellu-scan source.
#
# Usage: script/embed-belluscan.sh ARCHIVE_DIR TARGET
#   ARCHIVE_DIR  a folder with the release archives and SHA256SUMS made by bellu-scan/scripts/release.sh
#   TARGET       the Rust target triple of the bellud build, e.g. x86_64-unknown-linux-gnu
# Environment:
#   BELLU_SCAN_VERSION  expected bellu-scan version; default: the version in the archive name
#
# The archive is checked against SHA256SUMS, the binary is extracted to
# internal/scanners/sandbox/embedded/bellu-scan and its SHA-256 is written next to it.
# Then build with: go build -tags belluscan_embed ./cmd/bellud (or `bun run build:embed-scan`).
set -euo pipefail

dir=${1:?usage: embed-belluscan.sh ARCHIVE_DIR TARGET}
target=${2:?usage: embed-belluscan.sh ARCHIVE_DIR TARGET}
here="$(cd "$(dirname "$0")/.." && pwd)"
dest="$here/internal/scanners/sandbox/embedded"

[ -f "$dir/SHA256SUMS" ] || { echo "no SHA256SUMS in $dir" >&2; exit 1; }
shopt -s nullglob
if [ -n "${BELLU_SCAN_VERSION:-}" ]; then
  matches=("$dir"/bellu-scan-"$BELLU_SCAN_VERSION"-"$target".tar.gz "$dir"/bellu-scan-"$BELLU_SCAN_VERSION"-"$target".zip)
else
  matches=("$dir"/bellu-scan-*-"$target".tar.gz "$dir"/bellu-scan-*-"$target".zip)
fi
[ "${#matches[@]}" -eq 1 ] || { echo "expected one archive for $target in $dir, found ${#matches[@]}" >&2; exit 1; }
archive=${matches[0]}
name=$(basename "$archive")

want=$(awk -v f="$name" '$2 == f {print $1}' "$dir/SHA256SUMS")
[ -n "$want" ] || { echo "$name is not listed in SHA256SUMS" >&2; exit 1; }
got=$(sha256sum "$archive" | cut -d ' ' -f 1)
[ "$got" = "$want" ] || { echo "checksum mismatch for $name" >&2; exit 1; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
case "$archive" in
  *.zip) unzip -q "$archive" -d "$tmp"; exe=bellu-scan.exe ;;
  *) tar -xzf "$archive" -C "$tmp"; exe=bellu-scan ;;
esac
bin=$(find "$tmp" -name "$exe" -type f | head -n 1)
[ -n "$bin" ] || { echo "$exe not found in $name" >&2; exit 1; }

mkdir -p "$dest"
install -m 0755 "$bin" "$dest/bellu-scan"
sum=$(sha256sum "$dest/bellu-scan" | cut -d ' ' -f 1)
printf '%s\n' "$sum" > "$dest/bellu-scan.sha256"
echo "embedded $name ($sum)"
