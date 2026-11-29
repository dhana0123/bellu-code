#!/bin/sh
# Builds bellucode-terminal for one Rust target into target/<rust-target>/release/.
# The CLI build (packages/cli/script/bellucode-terminal.ts) embeds the binary from there.
#
# Usage: script/build.sh [rust-target]   (default: the host target)
#   script/build.sh x86_64-unknown-linux-gnu
#   script/build.sh x86_64-pc-windows-msvc   (from Linux: needs cargo-xwin, clang and lld)
#
# Requires Rust 1.90 (rust-toolchain.toml) and Zig 0.16.0 on PATH.
set -eu
cd "$(dirname "$0")/.."

target="${1:-$(rustc -vV | sed -n 's/^host: //p')}"
rustup target add "$target" >/dev/null

# Release builds pin a portable CPU through the Zig wrapper, like the release workflow.
BELLUCODE_REAL_ZIG="${BELLUCODE_REAL_ZIG:-$(command -v zig)}"
export BELLUCODE_REAL_ZIG
PATH="$PWD/script/release-bin:$PATH"
export PATH

case "$target" in
  *-windows-msvc)
    if [ "$(uname -s)" = "Linux" ] || [ "$(uname -s)" = "Darwin" ]; then
      # Zig needs the MSVC CRT and Windows SDK headers to build Ghostty's C++ parts. cargo-xwin
      # downloads them; a libc file passed to `zig build` points Zig at them.
      cargo xwin cache xwin >/dev/null
      xwin="${XWIN_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/cargo-xwin}/xwin"
      arch="${target%%-*}"
      tmp="$(mktemp -d)"
      trap 'rm -rf "$tmp"' EXIT
      cat >"$tmp/libc.txt" <<EOF
include_dir=$xwin/sdk/include/ucrt
sys_include_dir=$xwin/crt/include
crt_dir=$xwin/sdk/lib/ucrt/$arch
msvc_lib_dir=$xwin/crt/lib/$arch
kernel32_lib_dir=$xwin/sdk/lib/um/$arch
gcc_dir=
EOF
      cat >"$tmp/zig" <<EOF
#!/bin/sh
if [ "\${1:-}" = "build" ]; then exec "$BELLUCODE_REAL_ZIG" "\$@" --libc "$tmp/libc.txt"; fi
exec "$BELLUCODE_REAL_ZIG" "\$@"
EOF
      chmod +x "$tmp/zig"
      BELLUCODE_REAL_ZIG="$tmp/zig" cargo xwin build --locked --release --target "$target"
    else
      BELLUCODE_ZIG_CPU=baseline cargo build --locked --release --target "$target"
    fi
    ;;
  *)
    cargo build --locked --release --target "$target"
    ;;
esac

ls -l "target/$target/release/" | grep bellucode-terminal
