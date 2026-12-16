#!/usr/bin/env bash
# Test accounting for the copied bellu-scan workspace (Requirement 13.2).
#
# Runs `cargo test --workspace --no-fail-fast` in bellu-scan/ and compares, per test
# target, the number of tests run (passed + failed) and the number ignored with the
# committed baseline (tools/parity/rust-baseline.txt). Fewer tests run or more ignored
# tests than the baseline fails. Extra tests and new targets are allowed.
# A failing test fails the script as well.
#
# Baseline lines:  "<target> run=<n> ignored=<m>"  (one per test target, plus "TOTAL").
#
# Usage: tools/parity/rusttests.sh            compare against the baseline
#        tools/parity/rusttests.sh --print    print the current counts in baseline format
# Env:   BASELINE overrides the baseline path; ROOT overrides the New_Project root.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=${ROOT:-$(cd "$here/../.." && pwd)}
baseline=${BASELINE:-$here/rust-baseline.txt}
mode=${1:-compare}

log=$(mktemp); trap 'rm -f "$log"' EXIT
status=0
(cd "$root/bellu-scan" && cargo test --workspace --no-fail-fast) >"$log" 2>&1 || status=$?

counts() { # cargo output -> sorted "<target> run=<n> ignored=<m>" lines and TOTAL
  awk '
    /^[ \t]+Running / { t=$0; sub(/^[ \t]+Running /,"",t); sub(/ \(.*$/,"",t); next }
    /^[ \t]+Doc-tests / { t=$0; sub(/^[ \t]+/,"",t); next }
    /^test result: / {
      p=f=g=0
      if (match($0,/[0-9]+ passed/))  p=substr($0,RSTART,RLENGTH)+0
      if (match($0,/[0-9]+ failed/))  f=substr($0,RSTART,RLENGTH)+0
      if (match($0,/[0-9]+ ignored/)) g=substr($0,RSTART,RLENGTH)+0
      run[t]+=p+f; ign[t]+=g; tr+=p+f; ti+=g }
    END { for (k in run) print k " run=" run[k] " ignored=" ign[k]
          print "TOTAL run=" tr+0 " ignored=" ti+0 }' "$1" | LC_ALL=C sort
}

if [ "$mode" = "--print" ]; then
  counts "$log"
  exit $status
fi

[ -f "$baseline" ] || { echo "baseline not found: $baseline" >&2; exit 2; }

cur=$(mktemp); trap 'rm -f "$log" "$cur"' EXIT
counts "$log" > "$cur"

fail=0
if [ $status -ne 0 ]; then
  echo "cargo test exited with status $status" >&2
  grep -E '^(test .* FAILED|error)' "$log" | head -20 >&2 || true
  fail=1
fi

report=$(awk '
  function val(s, key,   m) { match(s, key "=[0-9]+"); return substr(s, RSTART+length(key)+1, RLENGTH-length(key)-1)+0 }
  NR==FNR { if ($0 ~ /^#/) next; r[$0 ~ /^TOTAL/ ? "TOTAL" : substr($0,1,index($0," run=")-1)] = $0; next }
  {
    k = ($0 ~ /^TOTAL/) ? "TOTAL" : substr($0,1,index($0," run=")-1)
    if (!(k in r)) next
    br=val(r[k],"run"); bi=val(r[k],"ignored")
    cr=val($0,"run");   ci=val($0,"ignored")
    seen[k]=1
    if (cr < br) print k ": run " br " -> " cr
    if (ci > bi) print k ": ignored " bi " -> " ci
  }
  END { for (k in r) if (!(k in seen)) print k ": target missing" }
' "$baseline" "$cur")
if [ -n "$report" ]; then
  echo "rust test counts differ from the baseline:" >&2
  echo "$report" | sed 's/^/  /' >&2
  fail=1
fi
[ $fail -eq 0 ] || exit 1
echo "rusttests: ok ($(grep '^TOTAL' "$cur"))"
