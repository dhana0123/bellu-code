#!/usr/bin/env sh
# Tests for stage-desktop-assets. Run: sh script/stage-desktop-assets.test.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
SUFFIXES="win-x64.exe mac-arm64.dmg mac-x64.dmg linux-x86_64.AppImage linux-amd64.deb linux-arm64.AppImage linux-arm64.deb"
STABLE="bellu-code-windows-x64.exe bellu-code-mac-arm64.dmg bellu-code-mac-x64.dmg bellu-code-linux-x64.AppImage bellu-code-linux-x64.deb bellu-code-linux-arm64.AppImage bellu-code-linux-arm64.deb"

mk() { d=$1; v=$2; mkdir -p "$d"; for s in $SUFFIXES; do printf '%s-%s' "$v" "$s" > "$d/bellu-code-$v-$s"; done; }

# every version: stable names exist, carry no version, and match the versioned bytes
for v in 0.1.0 1.22.333 2.0.0-rc.1; do
  d="$tmp/ok-$v"; mk "$d" "$v"
  "$here/stage-desktop-assets" "$d" "$v"
  for n in $STABLE; do
    [ -f "$d/$n" ] || fail "$v: missing $n"
    case "$n" in *"$v"*) fail "$n contains version";; esac
  done
  for s in $SUFFIXES; do
    cmp -s "$d/bellu-code-$v-$s" "$d/$(echo "$STABLE" | tr ' ' '\n' | sed -n "$(echo "$SUFFIXES" | tr ' ' '\n' | grep -nx "$s" | cut -d: -f1)p")" || fail "$v: content differs for $s"
    [ -f "$d/bellu-code-$v-$s" ] || fail "$v: versioned $s removed"
  done
done

# any one missing target: non-zero exit and no stable file written
for s in $SUFFIXES; do
  d="$tmp/miss-$s"; mk "$d" 0.1.0; rm "$d/bellu-code-0.1.0-$s"
  if "$here/stage-desktop-assets" "$d" 0.1.0 2>/dev/null; then fail "missing $s was accepted"; fi
  for n in $STABLE; do [ ! -e "$d/$n" ] || fail "wrote $n despite missing $s"; done
done
echo "ok"
