#!/bin/sh
# bellu-scan CI steps. Every CI workflow calls this script, so the checks are
# the same in the bellucode monorepo and in a future standalone repository.
#
# Usage: scripts/ci.sh STEP...
#   toolchain   install the toolchain pinned in rust-toolchain.toml plus rustfmt and clippy
#   fmt         cargo fmt --check
#   clippy      cargo clippy --all-targets -- -D warnings
#   build       cargo build
#   test        cargo test
#   boundary    fail on any manifest, source or build-script path outside bellu-scan/ (Req 42.2, 42.3)
#   provenance  forbidden reference-tool names in source/rules, and copied-code check against
#               the Reference_Corpus (~/scanner-ref or $BELLU_SCAN_REFERENCE; skipped with a notice if absent) (Req 37, 43.9)
#   standalone  copy bellu-scan/ alone into an empty temp folder, then build and test there (Req 42)
#   release-test  test the checksum steps of scripts/release.sh (Req 42.12)
#   ci-templates  test the CI templates in ci-templates/ (Req 35.3)
#   subtree     check that `git subtree split` yields a standalone repository; throwaway clone, no push (Req 42.13)
#   all         every step above except toolchain and subtree (subtree needs full history, run it on its own)
#
# The script runs from any working directory; it always acts on the
# bellu-scan folder that contains it.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

step() { printf '\n==> %s\n' "$*"; }

do_toolchain() {
	step "toolchain (rust-toolchain.toml + rustfmt, clippy)"
	command -v rustup >/dev/null 2>&1 || {
		echo "rustup is required" >&2
		exit 1
	}
	channel=$(sed -n 's/^channel *= *"\(.*\)".*/\1/p' rust-toolchain.toml)
	[ -n "$channel" ] || {
		echo "no channel in rust-toolchain.toml" >&2
		exit 1
	}
	rustup toolchain install "$channel" --profile minimal --component rustfmt --component clippy
	rustc --version
	cargo --version
}

do_fmt() {
	step "cargo fmt --check"
	cargo fmt --all --check
}

do_clippy() {
	step "cargo clippy --all-targets -- -D warnings"
	cargo clippy --locked --workspace --all-targets -- -D warnings
}

do_build() {
	step "cargo build"
	cargo build --locked --workspace
}

do_test() {
	step "cargo test"
	cargo test --locked --workspace
}

do_boundary() {
	step "boundary check (no path outside bellu-scan/)"
	cargo run --locked --quiet -p bellu-scan-boundary-check --bin boundary-check -- "$ROOT"
}

do_provenance() {
	step "provenance check (forbidden names, copied code)"
	cargo run --locked --quiet -p bellu-scan-provenance-check --bin provenance-check -- all "$ROOT"
}
do_release_test() {
	step "release script checksum tests"
	sh scripts/test-release.sh
}

do_ci_templates() {
	step "CI template tests"
	sh scripts/test-ci-templates.sh
}
do_subtree() {
	step "git subtree split publishing check"
	sh scripts/check-subtree.sh
}
do_standalone() {
	step "standalone copy build + test"
	base=${RUNNER_TEMP:-${TMPDIR:-/tmp}}
	tmp=$(mktemp -d "$base/bellu-scan-standalone.XXXXXX")
	# Remove the copy (and its build output) however the step ends.
	trap 'rm -rf "$tmp"' EXIT INT TERM
	dest="$tmp/bellu-scan"
	mkdir "$dest"
	# Copy the folder without build output or VCS data. tar keeps modes and
	# symlinks and is available on Linux, macOS and Git Bash.
	tar -C "$ROOT" \
		--exclude=./target --exclude=./fuzz/target --exclude=./.git \
		-cf - . | tar -C "$dest" -xf -
	echo "copied to $dest"
	# Nothing from the original checkout may leak in through the environment.
	(
		cd "$dest"
		unset CARGO_TARGET_DIR CARGO_MANIFEST_DIR
		cargo build --locked --workspace
		cargo test --locked --workspace
	)
	rm -rf "$tmp"
	trap - EXIT INT TERM
}

[ $# -gt 0 ] || {
	sed -n '5,19p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
}

for s in "$@"; do
	case "$s" in
	toolchain) do_toolchain ;;
	fmt) do_fmt ;;
	clippy) do_clippy ;;
	build) do_build ;;
	test) do_test ;;
	boundary) do_boundary ;;
	provenance) do_provenance ;;
	standalone) do_standalone ;;
	release-test) do_release_test ;;
	ci-templates) do_ci_templates ;;
	subtree) do_subtree ;;
	all)
		do_fmt
		do_clippy
		do_build
		do_test
		do_boundary
		do_provenance
		do_release_test
		do_ci_templates
		do_standalone
		;;
	*)
		echo "unknown step: $s" >&2
		exit 2
		;;
	esac
done
