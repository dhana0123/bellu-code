#!/usr/bin/env sh
# Bellu Code installer.
#
#   curl -fsSL <release>/install.sh | sh
#   sh install.sh --version 1.2.3
#
# Environment:
#   BELLU_RELEASE_URL  Release base URL (default https://github.com/dhana0123/bellu-code/releases).
#                      Files are read from <base>/download/v<version>/.
#   BELLU_VERSION      Version to install (default: latest release).
#   BELLU_INSTALL_DIR  Install folder (default ~/.bellu/bin).
#
# Nothing is written to the install folder unless the archive checksum matches SHA256SUMS.
set -eu

DEFAULT_RELEASE_URL="https://github.com/dhana0123/bellu-code/releases"
RELEASE_URL="${BELLU_RELEASE_URL:-$DEFAULT_RELEASE_URL}"
RELEASE_URL="${RELEASE_URL%/}"
INSTALL_DIR="${BELLU_INSTALL_DIR:-$HOME/.bellu/bin}"
version="${BELLU_VERSION:-}"
modify_path=1

err() { printf 'bellu install: %s\n' "$*" >&2; }
die() { err "$*"; exit 1; }
# print_banner shows the Bellu Code logo: "bellu" in gray, "code" in the brand orange.
print_banner() {
  if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    gray=$(printf '\033[38;2;140;140;140m'); orange=$(printf '\033[38;2;255;74;35m'); bold=$(printf '\033[1m'); reset=$(printf '\033[0m')
  else
    gray=''; orange=''; bold=''; reset=''
  fi
  printf '\n'
  printf '  %s%s%s   %s%s%s\n' "$gray" '█           █ █      ' "$reset" "$orange" '                █      ' "$reset"
  printf '  %s%s%s   %s%s%s\n' "$gray" '█▀▀▀█ █▀▀▀█ █ █ █   █' "$reset" "$orange" '█▀▀▀▀ █▀▀▀█ █▀▀▀█ █▀▀▀█' "$reset"
  printf '  %s%s%s   %s%s%s\n' "$gray" '█   █ █▀▀▀▀ █ █ █   █' "$reset" "$orange" '█     █   █ █   █ █▀▀▀▀' "$reset"
  printf '  %s%s%s   %s%s%s\n' "$gray" '█▄▄▄█ █▄▄▄▄ █ █ █▄▄▄█' "$reset" "$orange" '█▄▄▄▄ █▄▄▄█ █▄▄▄█ █▄▄▄▄' "$reset"
  printf '\n  Bellu Code %s is installed.\n' "$1"
  printf '  Type %sbellu%s in a project folder to get started.\n\n' "$bold" "$reset"
}

usage() {
  cat <<EOF
Bellu Code installer

Usage: install.sh [options]

Options:
  -h, --help              Show this help
  -v, --version <version> Install a specific version (default: latest)
      --no-modify-path    Do not print PATH instructions
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    -v|--version)
      [ -n "${2:-}" ] || die "--version requires a value"
      version="$2"; shift 2 ;;
    --no-modify-path) modify_path=0; shift ;;
    *) err "unknown option '$1'"; usage >&2; exit 2 ;;
  esac
done

# --- target detection -------------------------------------------------------
raw_os=$(uname -s)
raw_arch=$(uname -m)

case "$raw_os" in
  Linux*) os=linux ;;
  Darwin*) os=darwin ;;
  MINGW*|MSYS*|CYGWIN*) os=windows ;;
  *) die "unsupported operating system: $raw_os" ;;
esac

case "$raw_arch" in
  x86_64|amd64) arch=x64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported architecture: $raw_arch" ;;
esac

# An x64 shell under Rosetta on Apple silicon: use the native build.
if [ "$os" = darwin ] && [ "$arch" = x64 ]; then
  if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
    arch=arm64
  fi
fi

target="$os-$arch"
case "$target" in
  linux-x64|linux-arm64|darwin-x64|darwin-arm64|windows-x64) ;;
  *) die "unsupported target: $target (supported: linux-x64, linux-arm64, darwin-x64, darwin-arm64, windows-x64)" ;;
esac

# --- tools ------------------------------------------------------------------
command -v curl >/dev/null 2>&1 || die "'curl' is required"
if [ "$os" = windows ]; then
  command -v unzip >/dev/null 2>&1 || die "'unzip' is required"
  ext=zip
else
  command -v tar >/dev/null 2>&1 || die "'tar' is required"
  ext=tar.gz
fi

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d ' ' -f 1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
else
  die "'sha256sum' or 'shasum' is required to verify the download"
fi

# --- version ----------------------------------------------------------------
if [ -z "$version" ]; then
  final=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$RELEASE_URL/latest") \
    || die "could not look up the latest release at $RELEASE_URL/latest"
  version="${final##*/}"
  [ -n "$version" ] && [ "$version" != latest ] || die "could not determine the latest version"
fi
version="${version#v}"
case "$version" in
  *[!0-9A-Za-z.+_-]*|"") die "invalid version: $version" ;;
esac

archive="bellu-$version-$target.$ext"
base="$RELEASE_URL/download/v$version"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/bellu-install.XXXXXX") || die "could not create a temporary folder"
trap 'rm -rf "$tmp"' EXIT INT TERM

# --- download and verify ----------------------------------------------------
printf 'Installing Bellu Code %s (%s)\n' "$version" "$target"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || die "download failed: $base/$archive"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "download failed: $base/SHA256SUMS"

expected=$(awk -v f="$archive" '{n=$2; sub(/^\*/, "", n); if (n == f) {print $1; exit}}' "$tmp/SHA256SUMS")
[ -n "$expected" ] || die "SHA256SUMS has no entry for $archive"
actual=$(sha256 "$tmp/$archive")
if [ "$expected" != "$actual" ]; then
  die "checksum mismatch for $archive (expected $expected, got $actual); nothing installed"
fi

# --- extract and install ----------------------------------------------------
mkdir "$tmp/x"
if [ "$ext" = zip ]; then
  unzip -q "$tmp/$archive" -d "$tmp/x" || die "could not extract $archive"
  exe=.exe
else
  tar -xzf "$tmp/$archive" -C "$tmp/x" || die "could not extract $archive"
  exe=
fi
[ -f "$tmp/x/bellu$exe" ] || die "archive does not contain bellu$exe"

mkdir -p "$INSTALL_DIR" || die "could not create $INSTALL_DIR"
for f in "bellu$exe" "bellu-scan$exe"; do
  [ -f "$tmp/x/$f" ] || continue
  chmod 755 "$tmp/x/$f"
  cp "$tmp/x/$f" "$INSTALL_DIR/$f.new" && mv -f "$INSTALL_DIR/$f.new" "$INSTALL_DIR/$f" \
    || { rm -f "$INSTALL_DIR/$f.new"; die "could not write $INSTALL_DIR/$f"; }
done

printf 'Installed to %s\n' "$INSTALL_DIR"
if [ "$modify_path" = 1 ]; then
  case ":$PATH:" in
    *":$INSTALL_DIR:"*) ;;
    *)
      printf '\nAdd Bellu Code to your PATH:\n  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
      case "$(basename "${SHELL:-sh}")" in
        fish) printf '  (fish) fish_add_path %s\n' "$INSTALL_DIR" ;;
      esac
      ;;
  esac
fi
print_banner "$version"
