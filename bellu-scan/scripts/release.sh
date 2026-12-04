#!/bin/sh
# bellu-scan release packaging. Uses only files inside bellu-scan/, so the
# folder can become its own repository with no change (Requirement 42.12).
#
# Usage: scripts/release.sh COMMAND ...
#   package TARGET [OUTDIR]   build the release binary for the Rust target triple TARGET and write
#                             OUTDIR/bellu-scan-<version>-<TARGET>.tar.gz (.zip for Windows) plus
#                             a matching .sha256 file. OUTDIR defaults to dist/.
#   checksums DIR             write DIR/SHA256SUMS for every archive in DIR (sorted, one line each)
#   verify DIR                check every archive in DIR against DIR/SHA256SUMS
#   targets                   print the supported targets
#
# Supported targets (Requirement 40.3): x86_64-unknown-linux-gnu, aarch64-unknown-linux-gnu,
# x86_64-apple-darwin, aarch64-apple-darwin, x86_64-pc-windows-msvc. Build each target on a
# matching host (or one that has the linker for it); the script does not cross compile by itself.
#
# Each archive holds one folder bellu-scan-<version>-<TARGET>/ with the binary, LICENSE,
# README.md and CHANGELOG.md. On Linux the script fails if the binary needs any shared
# library other than the C library, the dynamic loader, libm, libgcc_s, libdl, libpthread and
# librt (Requirement 40.7).
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

TARGETS="x86_64-unknown-linux-gnu aarch64-unknown-linux-gnu x86_64-apple-darwin aarch64-apple-darwin x86_64-pc-windows-msvc"

die() {
	echo "release.sh: $*" >&2
	exit 1
}

version() {
	v=$(sed -n '/^\[workspace\.package\]/,/^\[/{s/^version *= *"\(.*\)".*/\1/p;}' Cargo.toml | head -n 1)
	[ -n "$v" ] || die "no workspace version in Cargo.toml"
	printf '%s' "$v"
}

# sha256 of one file, hash only, on Linux, macOS and Git Bash.
sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		die "need sha256sum or shasum"
	fi
}

valid_target() {
	for t in $TARGETS; do [ "$t" = "$1" ] && return 0; done
	return 1
}

check_linux_deps() {
	bin=$1
	command -v ldd >/dev/null 2>&1 || {
		echo "ldd not found, skipping the dynamic dependency check" >&2
		return 0
	}
	bad=$(ldd "$bin" 2>/dev/null | awk '{print $1}' | grep -v -E '^(linux-vdso|ld-linux|libc\.|libm\.|libgcc_s\.|libdl\.|libpthread\.|librt\.|/lib)' || true)
	[ -z "$bad" ] || die "binary depends on libraries beyond the C library: $bad"
}

do_package() {
	target=${1:-}
	[ -n "$target" ] || die "package needs a TARGET"
	valid_target "$target" || die "unsupported target $target (supported: $TARGETS)"
	out=${2:-dist}
	ver=$(version)
	cargo build --locked --release -p bellu-scan-cli --target "$target"
	case "$target" in
	*windows*) exe=bellu-scan.exe ;;
	*) exe=bellu-scan ;;
	esac
	bin="target/$target/release/$exe"
	[ -f "$bin" ] || die "build did not produce $bin"
	case "$target" in
	*linux*) [ "$(uname -s)" != Linux ] || [ "$(uname -m)" != "${target%%-*}" ] || check_linux_deps "$bin" ;;
	esac
	name="bellu-scan-$ver-$target"
	mkdir -p "$out"
	out=$(cd "$out" && pwd)
	stage=$(mktemp -d "${TMPDIR:-/tmp}/bellu-scan-release.XXXXXX")
	trap 'rm -rf "$stage"' EXIT INT TERM
	mkdir "$stage/$name"
	cp "$bin" LICENSE README.md CHANGELOG.md "$stage/$name/"
	case "$target" in
	*windows*)
		archive="$name.zip"
		(cd "$stage" && zip -q -r "$out/$archive" "$name")
		;;
	*)
		archive="$name.tar.gz"
		# Fixed owner and sorted names keep the archive layout stable between runs.
		(cd "$stage" && tar --owner=0 --group=0 --numeric-owner --sort=name -czf "$out/$archive" "$name" 2>/dev/null ||
			tar -czf "$out/$archive" "$name")
		;;
	esac
	printf '%s  %s\n' "$(sha256_of "$out/$archive")" "$archive" >"$out/$archive.sha256"
	echo "wrote $out/$archive"
	cat "$out/$archive.sha256"
}

archives_in() {
	(cd "$1" && ls -1 | grep -E '^bellu-scan-.*\.(tar\.gz|zip)$' | LC_ALL=C sort) || true
}

do_checksums() {
	dir=${1:-}
	[ -d "$dir" ] || die "checksums needs a directory"
	list=$(archives_in "$dir")
	[ -n "$list" ] || die "no archives in $dir"
	: >"$dir/SHA256SUMS"
	for f in $list; do
		printf '%s  %s\n' "$(sha256_of "$dir/$f")" "$f" >>"$dir/SHA256SUMS"
	done
	cat "$dir/SHA256SUMS"
}

do_verify() {
	dir=${1:-}
	[ -f "$dir/SHA256SUMS" ] || die "no SHA256SUMS in ${dir:-<none>}"
	list=$(archives_in "$dir")
	[ -n "$list" ] || die "no archives in $dir"
	for f in $list; do
		want=$(awk -v f="$f" '$2 == f {print $1}' "$dir/SHA256SUMS")
		[ -n "$want" ] || die "$f is not listed in SHA256SUMS"
		[ "$(sha256_of "$dir/$f")" = "$want" ] || die "checksum mismatch for $f"
		echo "ok  $f"
	done
	# Every listed file must exist: a missing archive is a failed release.
	awk '{print $2}' "$dir/SHA256SUMS" | while read -r f; do
		[ -f "$dir/$f" ] || die "$f is listed in SHA256SUMS but missing"
	done
}

[ $# -gt 0 ] || {
	sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
}
cmd=$1
shift
case "$cmd" in
package) do_package "$@" ;;
checksums) do_checksums "$@" ;;
verify) do_verify "$@" ;;
targets) for t in $TARGETS; do echo "$t"; done ;;
*) die "unknown command: $cmd" ;;
esac
