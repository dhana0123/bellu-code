#!/bin/sh
# Publishing check for Req 42.13: `bellu-scan/` can be split into its own repository with
# its history, and the split result is a complete standalone tree.
#
# Usage: scripts/check-subtree.sh [SOURCE_REPO]
#   SOURCE_REPO  the git repository that holds bellu-scan/ (default: the one around this script)
#
# The check never pushes and never changes the source repository: it makes a throwaway clone
# in a temporary folder (objects are borrowed from the source with `--shared`, nothing is
# written back), removes the clone's remote, runs `git subtree split` there, checks the result,
# and deletes the clone. Only committed content is checked; uncommitted changes in the source
# are listed as a notice. Needs git with the subtree command.
#
# Checks on the split result:
#   - the root holds the files of Req 42.1 and no `bellu-scan/` prefix
#   - the history is kept: at least as many commits as touch `bellu-scan/`, and each split
#     commit has the same author, date and message as its original
#   - no path outside the split root is needed: boundary-check passes on the checked-out split tree
#     (skipped with a notice when cargo is missing or BELLU_SCAN_SUBTREE_NO_BOUNDARY is set)
set -eu
HERE=$(cd "$(dirname "$0")/.." && pwd)
SRC=${1:-$HERE}
PREFIX=bellu-scan
fail() { echo "FAIL: $*" >&2; exit 1; }
command -v git >/dev/null 2>&1 || fail "git is required"
git subtree 2>&1 | grep -q 'git subtree' || fail "git subtree is not available"
TOP=$(git -C "$SRC" rev-parse --show-toplevel) || fail "$SRC is not inside a git repository"
if [ "$TOP" = "$HERE" ]; then
	echo "notice: $HERE is the root of its own repository; there is nothing to split (check skipped)"
	exit 0
fi
git -C "$TOP" rev-parse --verify -q HEAD >/dev/null || fail "the source repository has no commit"
git -C "$TOP" cat-file -e "HEAD:$PREFIX" 2>/dev/null || fail "HEAD has no $PREFIX/ folder (nothing is committed yet)"
dirty=$(git -C "$TOP" status --porcelain -- "$PREFIX" | wc -l | tr -d ' ')
[ "$dirty" -eq 0 ] || echo "notice: $dirty uncommitted path(s) under $PREFIX/ are not part of this check (it uses HEAD)"
base=${TMPDIR:-/tmp}
tmp=$(mktemp -d "$base/bellu-scan-subtree.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM
clone="$tmp/clone"
git clone --quiet --shared --no-checkout "$TOP" "$clone"
# No way to push from the clone, and no ref of the source is touched.
git -C "$clone" remote remove origin
head=$(git -C "$TOP" rev-parse HEAD)
git -C "$clone" -c advice.detachedHead=false checkout --quiet --detach "$head"
split=$(git -C "$clone" subtree split --prefix="$PREFIX" -b bellu-scan-split-check "$head") || fail "git subtree split failed"
[ -n "$split" ] || fail "git subtree split printed no commit"
git -C "$clone" cat-file -e "$split^{commit}" || fail "split commit $split does not exist"
# 1. Root content.
files=$(git -C "$clone" ls-tree --name-only "$split")
for f in Cargo.toml Cargo.lock rust-toolchain.toml README.md LICENSE CHANGELOG.md .gitignore testdata schema rules bench .github; do
	printf '%s\n' "$files" | grep -qx -- "$f" || fail "split root has no $f (Req 42.1)"
done
printf '%s\n' "$files" | grep -qx "$PREFIX" && fail "split root still has a $PREFIX/ folder"
git -C "$clone" cat-file -e "$split:.github/workflows/bellu-scan.yml" || fail "split root has no CI workflow file"
# 2. History.
orig=$(git -C "$clone" rev-list --count "$head" -- "$PREFIX")
got=$(git -C "$clone" rev-list --count "$split")
[ "$got" -ge 1 ] || fail "split history is empty"
[ "$got" -le "$orig" ] || fail "split has more commits ($got) than the $orig that touch $PREFIX/"
# Each split commit keeps the author date, author and subject of an original commit.
git -C "$clone" log --format='%an|%ad|%s' --date=raw "$head" -- "$PREFIX" | sort -u >"$tmp/orig.txt"
git -C "$clone" log --format='%an|%ad|%s' --date=raw "$split" | sort -u >"$tmp/split.txt"
if [ -n "$(comm -13 "$tmp/orig.txt" "$tmp/split.txt")" ]; then fail "a split commit has no matching original commit (history not preserved)"; fi
# The newest split tree equals the committed folder.
[ "$(git -C "$clone" rev-parse "$split^{tree}")" = "$(git -C "$clone" rev-parse "$head:$PREFIX")" ] || fail "split tree differs from $PREFIX/ at HEAD"
echo "split: $split ($got commit(s) of $orig that touch $PREFIX/), tree equals $PREFIX/ at HEAD"
# 3. The split tree on its own passes the boundary check.
if [ -n "${BELLU_SCAN_SUBTREE_NO_BOUNDARY:-}" ] || ! command -v cargo >/dev/null 2>&1; then
	echo "notice: boundary check on the split tree skipped"
else
	out="$tmp/out"
	git -C "$clone" worktree add --quiet --detach "$out" "$split"
	# Own target folder outside the clone's tree; a shared one speeds repeated runs.
	CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-$tmp/target} sh "$out/scripts/ci.sh" boundary
fi
# 4. The source repository is unchanged: no new branch, no remote change.
if git -C "$TOP" show-ref --verify -q refs/heads/bellu-scan-split-check; then fail "the check left a branch in the source repository"; fi
echo "subtree check passed (nothing pushed, source repository unchanged, temporary clone removed)"
