#!/usr/bin/env sh
# Tests for check-release-assets with a stub gh. Run: sh script/check-release-assets.test.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
V=0.1.0
SUFFIXES="win-x64.exe mac-arm64.dmg mac-x64.dmg linux-x86_64.AppImage linux-amd64.deb linux-arm64.AppImage linux-arm64.deb"
STABLE="bellu-code-windows-x64.exe bellu-code-mac-arm64.dmg bellu-code-mac-x64.dmg bellu-code-linux-x64.AppImage bellu-code-linux-x64.deb bellu-code-linux-arm64.AppImage bellu-code-linux-arm64.deb"

# Stub gh: reads the fixture directory in $FIXTURE (asset names = files; sums = SHA256SUMS-desktop).
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gh" <<'STUB'
#!/usr/bin/env sh
case "$2" in
  view) ls "$FIXTURE" ;;
  download) cp "$FIXTURE/SHA256SUMS-desktop" "$9/SHA256SUMS-desktop" ;;
esac
STUB
chmod +x "$tmp/bin/gh"
run() { FIXTURE=$1 PATH="$tmp/bin:$PATH" "$here/check-release-assets" "$V" x/y >/dev/null 2>&1; }

good() {
  d=$1; mkdir -p "$d"; : > "$d/SHA256SUMS-desktop"
  # shellcheck disable=SC2086
  set -- $STABLE
  for s in $SUFFIXES; do
    printf 'data-%s' "$s" > "$d/bellu-code-$V-$s"; cp "$d/bellu-code-$V-$s" "$d/$1"; shift
    ( cd "$d" && sha256sum "bellu-code-$V-$s" >> SHA256SUMS-desktop )
  done
  # shellcheck disable=SC2086
  set -- $STABLE
  for s in $SUFFIXES; do ( cd "$d" && sha256sum "$1" >> SHA256SUMS-desktop ); shift; done
}

good "$tmp/ok"; run "$tmp/ok" || fail "complete release rejected"

good "$tmp/nosum"; rm "$tmp/nosum/SHA256SUMS-desktop"; run "$tmp/nosum" && fail "missing checksum file accepted"
for n in $STABLE; do
  good "$tmp/m-$n"; rm "$tmp/m-$n/$n"; run "$tmp/m-$n" && fail "missing $n accepted"
done
good "$tmp/diff"; sed -i '$ s/^./0/' "$tmp/diff/SHA256SUMS-desktop"; run "$tmp/diff" && fail "checksum mismatch accepted"
echo ok
