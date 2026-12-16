#!/usr/bin/env bash
# Test accounting for the copied bellud Go packages (Requirement 12.6).
#
# Runs `go test -list . <pkgs>` over every package named in the committed
# baseline (tools/parity/bellud-tests.txt) and compares:
#   - test names:   "test <pkg> <Name>"      (a deleted or renamed test fails)
#   - skip markers: "skip <file> <count>"    (a newly added skip marker fails)
# Tests and skip markers that are not in the baseline are new code and are allowed,
# except that the skip count of a baselined file must not grow.
#
# Usage: tools/parity/gotests.sh            compare against the baseline
#        tools/parity/gotests.sh --print    print the current state in baseline format
# Env:   BASELINE overrides the baseline path; ROOT overrides the module root.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=${ROOT:-$(cd "$here/../.." && pwd)}
baseline=${BASELINE:-$here/bellud-tests.txt}
mode=${1:-compare}
cd "$root"

module=$(go list -m)

# Package directories to account for (relative to the module root).
pkgs_from_baseline() { awk '$1=="test"{print $2}' "$baseline" | sort -u; }

skip_counts() { # <dir>... -> "skip <file> <n>" for every *_test.go file with skip markers
  local d
  for d in "$@"; do
    [ -d "$d" ] || continue
    find "$d" -maxdepth 1 -name '*_test.go' -print0 |
      { xargs -0 -r grep -cHE '\.(Skip|Skipf|SkipNow)\(|testing\.Short\(\)' || true; } |
      awk -F: '$2>0{print "skip " $1 " " $2}' || true
  done
}

list_tests() { # <pkg dir>... -> "test <pkg> <Name>"
  local dirs=("$@") out
  [ ${#dirs[@]} -gt 0 ] || return 0
  # Packages that no longer exist are reported by the comparison as missing tests.
  local existing=() d
  for d in "${dirs[@]}"; do [ -d "$d" ] && existing+=("./$d"); done
  [ ${#existing[@]} -gt 0 ] || return 0
  out=$(go test -list . "${existing[@]}") || { echo "go test -list failed" >&2; return 1; }
  printf '%s\n' "$out" | awk -v mod="$module" '
    /^(ok|FAIL|\?)[ \t]/ {
      pkg=$2; sub("^" mod "/?", "", pkg); if (pkg=="") pkg="."
      for (i=0;i<n;i++) print "test " pkg " " names[i]
      n=0; next }
    /^(Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*$/ { names[n++]=$1 }'
}

current() {
  local pkgs
  mapfile -t pkgs < <(pkgs_from_baseline)
  { list_tests "${pkgs[@]}"; skip_counts "${pkgs[@]}"; } | LC_ALL=C sort -u
}

if [ "$mode" = "--print" ]; then
  # Print for every package directory that has tests (used to capture a baseline).
  mapfile -t all < <(find cmd internal script -name '*_test.go' -not -path '*/testdata/*' -printf '%h\n' 2>/dev/null | sort -u)
  { list_tests "${all[@]}"; skip_counts "${all[@]}"; } | LC_ALL=C sort -u
  exit 0
fi

[ -f "$baseline" ] || { echo "baseline not found: $baseline" >&2; exit 2; }

cur=$(mktemp); base=$(mktemp); trap 'rm -f "$cur" "$base"' EXIT
current > "$cur"
grep -E '^(test|skip) ' "$baseline" | LC_ALL=C sort -u > "$base"

fail=0
missing=$(LC_ALL=C comm -23 <(grep '^test ' "$base") <(grep '^test ' "$cur") || true)
if [ -n "$missing" ]; then
  echo "tests in the baseline that no longer exist:" >&2
  echo "$missing" | sed 's/^/  /' >&2
  fail=1
fi

# A skip count may not exceed the baseline count for the same file (new files: any skip is new).
grown=$(awk '
  NR==FNR { if ($1=="skip") b[$2]=$3; next }
  $1=="skip" { allowed = ($2 in b) ? b[$2] : 0; if ($3 > allowed) print $2 ": " allowed " -> " $3 }
' "$base" "$cur")
if [ -n "$grown" ]; then
  echo "skip markers added beyond the baseline:" >&2
  echo "$grown" | sed 's/^/  /' >&2
  fail=1
fi

if [ $fail -ne 0 ]; then exit 1; fi
echo "gotests: ok ($(grep -c '^test ' "$cur") tests, $(grep -c '^skip ' "$cur") files with skip markers)"
