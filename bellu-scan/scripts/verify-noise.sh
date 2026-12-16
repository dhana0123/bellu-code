#!/usr/bin/env bash
# Verify that a bellu-scan run on the bellucode repo is free of known noise
# and still finds the known real issues (spec scan-noise-and-bom, Req 8.1-8.6).
#
# Usage: bellu-scan/scripts/verify-noise.sh [target]
#   target    repo to scan (default: the repo holding this script)
#   BELLU_SCAN  binary to run (default: bellu-scan/target/release/bellu-scan
#               if present, else bellu-scan on PATH)
#   REP       report path (default: ./rep.json)
#   MAX_ABOVE_INFO  allowed findings above info (default: 20)
#
# Runs one scan and keeps only the report. Exits 0 when every check passes,
# 1 when any check fails, 2 on a usage or setup error.
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
scan_root=$(cd "$script_dir/.." && pwd)
repo_root=$(cd "$scan_root/.." && pwd)
spec_dir="$repo_root/.kiro/specs/scan-noise-and-bom"

target=${1:-$repo_root}
target=$(cd "$target" && pwd)
rep=${REP:-$PWD/rep.json}
max_above_info=${MAX_ABOVE_INFO:-20}
baseline="$spec_dir/baseline.json"
ignore_file="$target/.bellu-scan-ignore"
sprite="packages/ui/src/components/provider-icons/sprite.svg"

if [[ -n ${BELLU_SCAN:-} ]]; then
  bin=$BELLU_SCAN
elif [[ -x $scan_root/target/release/bellu-scan ]]; then
  bin=$scan_root/target/release/bellu-scan
elif command -v bellu-scan >/dev/null 2>&1; then
  bin=$(command -v bellu-scan)
else
  echo "verify-noise: no bellu-scan binary (set BELLU_SCAN)" >&2
  exit 2
fi

# Known real issues (Req 8.5): rule id and file, as found in baseline.json.
KNOWN_REAL=(
  "iac.docker.no-healthcheck packages/cli/Dockerfile"
  "iac.docker.base-image-latest-tag packages/cli/Dockerfile"
  "iac.ci.gha-no-permissions .github/workflows/check.yml"
  "iac.ci.gha-action-not-pinned bellu-scan/ci-templates/github-actions.yml"
  "crypto.javascript.weak-hash packages/util/src/hash.ts"
)
REQUIRED_ENGINES=(iac secrets crypto)

# ---------------------------------------------------------------------------
# Lists copied from bellu-scan/crates/bellu-scan-walker/src/classify.rs
# (NOISE_DIRS, TEST_DIRS, is_test_file). Keep them in sync with that file.
NOISE_DIRS=(node_modules vendor third_party third-party target dist build .git)
TEST_DIRS=(test tests __tests__ spec specs testdata test-data test_data
  testfixtures fixture fixtures __fixtures__ mock mocks __mocks__
  __snapshots__ e2e example examples sample samples bench benches
  benchmark benchmarks)

in_list() {
  local needle=$1 x
  shift
  for x in "$@"; do [[ $x == "$needle" ]] && return 0; done
  return 1
}

# Port of classify.rs is_test_file (file name only).
is_test_file() {
  local name=$1 stem=${1%%.*}
  [[ $name == conftest.py || $name == tests.rs || $name == test.rs ||
    $stem == test_* ]] && return 0
  [[ $name == *.test.* || $name == *.spec.* || $name == *.stories.* ||
    $name == *.story.* || $name == *.e2e.* ]] && return 0
  [[ $stem == *_test || $stem == *_tests || $stem == *_spec ]] && return 0
  if [[ $name == *.java || $name == *.kt || $name == *.cs ||
    $name == *.swift || $name == *.scala ]] && ((${#stem} > 4)) &&
    [[ $stem == *Test || $stem == *Tests || $stem == *Spec ]] &&
    [[ $stem == [[:upper:]]* ]]; then
    return 0
  fi
  return 1
}

# Prints the noise/test reason for a path, or nothing.
noise_reason() {
  local rel=$1 seg dirs name segs=()
  name=${rel##*/}
  if [[ $rel == */* ]]; then dirs=${rel%/*}; else dirs=""; fi
  IFS=/ read -ra segs <<<"$dirs"
  for seg in ${segs[@]+"${segs[@]}"}; do
    [[ -z $seg ]] && continue
    if in_list "$seg" "${NOISE_DIRS[@]}"; then echo "noise dir '$seg'"; return; fi
    if in_list "$seg" "${TEST_DIRS[@]}"; then echo "test dir '$seg'"; return; fi
  done
  if is_test_file "$name"; then echo "test file name"; fi
}

# ---------------------------------------------------------------------------
# Rules copied from bellu-scan/crates/bellu-scan-secrets/src/nondata.rs
# (is_non_data_file). Keep them in sync with that file.
NONDATA_MANIFESTS=(package.json package-lock.json bun.lock bun.lockb yarn.lock
  pnpm-lock.yaml cargo.toml cargo.lock go.mod go.sum poetry.lock pipfile.lock
  pyproject.toml gemfile.lock composer.json composer.lock pom.xml)
NONDATA_LICENSE_PREFIXES=(license licence notice copying authors contributors)
NONDATA_LEGAL_WORDS=(privacy terms tos legal)

# split_words from nondata.rs: split at - _ . space and at a lower->upper
# change; lowercase the words. ASCII only, which covers this repo.
legal_name() {
  local name=$1 words w prev=""
  words=$(printf '%s' "$name" | sed -E 's/([a-z])([A-Z])/\1 \2/g; s/[-_. ]+/ /g' |
    tr '[:upper:]' '[:lower:]')
  for w in $words; do
    in_list "$w" "${NONDATA_LEGAL_WORDS[@]}" && return 0
    [[ $prev == privacy && $w == policy ]] && return 0
    prev=$w
  done
  return 1
}

is_non_data_file() {
  local rel=$1 name parent lower p
  name=${rel##*/}
  if [[ $rel == */* ]]; then parent=${rel%/*}; parent=${parent##*/}; else parent=""; fi
  lower=$(printf '%s' "$name" | tr '[:upper:]' '[:lower:]')
  in_list "$lower" "${NONDATA_MANIFESTS[@]}" && return 0
  [[ $lower == *.gemspec || $lower == *.nuspec ]] && return 0
  for p in "${NONDATA_LICENSE_PREFIXES[@]}"; do [[ $lower == "$p"* ]] && return 0; done
  [[ $lower == *.license || ($lower == *.txt && $lower == *license*) ]] && return 0
  [[ $lower == *.svg ]] && return 0
  legal_name "$name" && return 0
  [[ -n $parent ]] && legal_name "$parent" && return 0
  return 1
}

# ---------------------------------------------------------------------------
# Ignore_File glob test. Entries are gitignore-style globs relative to the
# target; `*` and `**` both match across `/` here, which is what the entries
# in .bellu-scan-ignore need. An entry without a `/` matches any segment.
IGNORE_GLOBS=()
if [[ -f $ignore_file ]]; then
  while IFS= read -r line || [[ -n $line ]]; do
    line=${line%$'\r'}
    [[ -z ${line//[[:space:]]/} || $line == \#* || $line == \!* ]] && continue
    IGNORE_GLOBS+=("$line")
  done <"$ignore_file"
fi

ignore_match() {
  local rel=$1 g seg segs=()
  IFS=/ read -ra segs <<<"$rel"
  for g in ${IGNORE_GLOBS[@]+"${IGNORE_GLOBS[@]}"}; do
    g=${g#/}
    g=${g%/}
    if [[ $g == */* ]]; then
      # shellcheck disable=SC2053 # glob match on purpose
      [[ $rel == $g || $rel == $g/* ]] && { echo "$1"; return 0; }
    else
      for seg in "${segs[@]}"; do
        # shellcheck disable=SC2053
        [[ $seg == $g ]] && { echo "$1"; return 0; }
      done
    fi
  done
  return 1
}

# ---------------------------------------------------------------------------
# JSON extraction: jq if present, else bun.
if command -v jq >/dev/null 2>&1; then
  json_engines() { jq -r '.engines[]? | [.name, (.status // "")] | @tsv' "$1"; }
  json_findings() { jq -r '.findings[]? | [.severity, .rule_id, (.file // "")] | @tsv' "$1"; }
elif command -v bun >/dev/null 2>&1; then
  json_engines() {
    bun -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));
      for (const e of r.engines??[]) console.log(`${e.name}\t${e.status??""}`)' "$1"
  }
  json_findings() {
    bun -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));
      for (const f of r.findings??[]) console.log(`${f.severity}\t${f.rule_id}\t${f.file??""}`)' "$1"
  }
else
  echo "verify-noise: need jq or bun to read the report" >&2
  exit 2
fi

# ---------------------------------------------------------------------------
echo "verify-noise: scanning $target with $bin"
scan_home=$(mktemp -d)
trap 'rm -rf "$scan_home"' EXIT
rm -f "$rep"
set +e
HOME=$scan_home "$bin" scan --engines iac,secrets,crypto --format json -o "$rep" "$target"
scan_rc=$?
set -e
echo "verify-noise: scan exit code $scan_rc, report $rep"
if [[ ! -s $rep ]]; then
  echo "FAIL: scan wrote no report" >&2
  exit 1
fi

failures=()
fail() { failures+=("$1"); }

# Req 8.6: each engine present with status "ran".
engines_tsv=$(json_engines "$rep")
for e in "${REQUIRED_ENGINES[@]}"; do
  status=$(awk -F'\t' -v e="$e" '$1 == e { print $2; exit }' <<<"$engines_tsv")
  if [[ -z $status ]]; then
    fail "engine $e: no result section in engines[]"
  elif [[ $status != ran ]]; then
    fail "engine $e: status '$status'"
  fi
done

findings_tsv=$(json_findings "$rep")
total=0
above_info=0
[[ -n $findings_tsv ]] && total=$(wc -l <<<"$findings_tsv")

# Git-ignored files, one git call for all finding files.
declare -A git_ignored=()
if git -C "$target" rev-parse --git-dir >/dev/null 2>&1 && [[ -n $findings_tsv ]]; then
  while IFS= read -r p; do
    [[ -n $p ]] && git_ignored[$p]=1
  done < <(cut -f3 <<<"$findings_tsv" | sort -u | grep -v '^$' |
    git -C "$target" check-ignore --stdin 2>/dev/null || true)
fi

declare -A seen_path=()
declare -A found_key=()
if [[ -n $findings_tsv ]]; then
  while IFS=$'\t' read -r sev rule file; do
    [[ $sev != info ]] && above_info=$((above_info + 1))
    found_key["$rule $file"]=1
    [[ -z $file ]] && continue

    # Req 8.3: PII rule on a Non_Data_File.
    if [[ $rule == secrets.data-classification.* ]] && is_non_data_file "$file"; then
      fail "PII finding on Non_Data_File: $rule $file"
    fi
    # Req 8.4: phone finding on the sprite.
    if [[ $rule == secrets.data-classification.phone && $file == "$sprite" ]]; then
      fail "phone finding on sprite: $file"
    fi

    # Req 8.2: path checks, once per file.
    [[ -n ${seen_path[$file]:-} ]] && continue
    seen_path[$file]=1
    reason=$(noise_reason "$file")
    [[ -n $reason ]] && fail "finding on excluded path ($reason): $file"
    [[ -n ${git_ignored[$file]:-} ]] && fail "finding on git-ignored path: $file"
    ignore_match "$file" >/dev/null && fail "finding on Ignore_File path: $file"
  done <<<"$findings_tsv"
fi

# Req 8.1: findings above info.
if ((above_info > max_above_info)); then
  fail "findings above info: $above_info (max $max_above_info)"
fi

# Req 8.5: known real issues, checked against the baseline first.
baseline_tsv=""
[[ -f $baseline ]] && baseline_tsv=$(json_findings "$baseline")
for k in "${KNOWN_REAL[@]}"; do
  rule=${k%% *}
  file=${k#* }
  if [[ -n $baseline_tsv ]] &&
    ! awk -F'\t' -v r="$rule" -v f="$file" '$2 == r && $3 == f { ok = 1 } END { exit !ok }' <<<"$baseline_tsv"; then
    echo "warning: known real issue not in baseline.json: $rule $file" >&2
  fi
  [[ -n ${found_key["$rule $file"]:-} ]] || fail "missing known real issue: $rule $file"
done

echo
echo "Summary"
echo "  engines:           $(tr '\t\n' '=,' <<<"$engines_tsv" | sed 's/,$//')"
echo "  findings:          $total"
echo "  above info:        $above_info (max $max_above_info)"
echo "  files with finds:  ${#seen_path[@]}"
echo "  known real issues: ${#KNOWN_REAL[@]} required"
if ((${#failures[@]} > 0)); then
  echo
  echo "FAILED checks (${#failures[@]}):"
  printf '  - %s\n' "${failures[@]}"
  exit 1
fi
echo
echo "All checks passed."
