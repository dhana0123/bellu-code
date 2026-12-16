#!/usr/bin/env bash
# Generates THIRD_PARTY_NOTICES.md from the dependencies that ship in the New_Project
# (Requirement 4, criterion 8).
#
#   Go          go-licenses over ./cmd/bellu (linux, darwin, windows; CGO_ENABLED=0), the module
#               license and NOTICE files are copied word for word from the module cache
#   Rust        cargo-about over bellu-scan/crates/bellu-scan-cli (configured by about.toml)
#   JavaScript  pnpm licenses list --prod over web/
#
# Usage: tools/notices/gen.sh            write THIRD_PARTY_NOTICES.md
#        tools/notices/gen.sh --check    regenerate, fail with a diff when the file differs
#
# Tools (fail closed when missing): go, go-licenses, cargo, cargo-about, and pnpm unless no
# package under web/ declares production dependencies.
# Install: go install github.com/google/go-licenses@v1.6.0
#          cargo install cargo-about --locked --features cli
#
# Output is independent of the host: sorted with LC_ALL=C, no absolute paths, LF line endings.
set -euo pipefail
export LC_ALL=C
root="$(cd "$(dirname "$0")/../.." && pwd)"
here="$root/tools/notices"
out="$root/THIRD_PARTY_NOTICES.md"
check=""
case "${1:-}" in
  --check) check=1 ;;
  '') ;;
  *) echo "usage: $0 [--check]" >&2; exit 2 ;;
esac
need() { command -v "$1" >/dev/null 2>&1 || { echo "notices: $1 not found on PATH. $2" >&2; exit 1; }; }
need go "Install Go."
need cargo "Install the Rust toolchain."
gl="$(command -v go-licenses || true)"
[ -n "$gl" ] || gl="$(go env GOPATH)/bin/go-licenses"
[ -x "$gl" ] || { echo "notices: go-licenses not found. Run: go install github.com/google/go-licenses@v1.6.0" >&2; exit 1; }
cargo about --version >/dev/null 2>&1 || { echo "notices: cargo-about not found. Run: cargo install cargo-about --locked --features cli" >&2; exit 1; }

tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
cd "$root"
mod="$(go list -m)"

# ---------------------------------------------------------------- Go
# Modules whose license text this script cannot get from go-licenses: the classifier reports
# "Unknown" although the module root carries a recognised license file. Reviewed by hand.
#   module path                         SPDX id
overrides='github.com/segmentio/asm MIT
modernc.org/mathutil BSD-3-Clause
github.com/xi2/xz CC0-1.0'
# License ids that need no notice (public-domain dedications).
nonotice='CC0-1.0 0BSD Unlicense'

printf '{{range .}}{{.Name}}\t{{.Version}}\t{{.LicenseName}}\t{{.LicensePath}}\n{{end}}' >"$tmp/tpl"
: >"$tmp/pkgs"; : >"$tmp/spdx"
for goos in linux darwin windows; do
  export GOOS=$goos CGO_ENABLED=0
  go list -deps -f '{{.ImportPath}}	{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{.Dir}}{{end}}{{end}}' ./cmd/bellu |
    awk -F'\t' '$2 != "" {print}' >>"$tmp/pkgs"
  "$gl" report ./cmd/bellu --ignore "$mod" --template "$tmp/tpl" 2>/dev/null >>"$tmp/spdx"
done
unset GOOS CGO_ENABLED
sort -u -o "$tmp/pkgs" "$tmp/pkgs"
cut -f2- "$tmp/pkgs" | sort -u >"$tmp/mods"   # path, version, dir
# module path -> SPDX id of a package whose license file lies inside the module directory
awk -F'\t' 'NR==FNR { dir[$1]=$3; n++; mp[n]=$1; next }
  $3 != "Unknown" && $4 != "" { for (i=1;i<=n;i++) if (index($4, dir[mp[i]] "/")==1) { s[mp[i]]=$3 } }
  END { for (p in s) print p "\t" s[p] }' "$tmp/mods" "$tmp/spdx" | sort >"$tmp/modspdx"

emit_go() {
  local mpath ver dir id lic f name shown=0
  while IFS=$'\t' read -r mpath ver dir; do
    id="$(awk -F'\t' -v m="$mpath" '$1==m {print $2}' "$tmp/modspdx")"
    if [ -z "$id" ] || [ "$id" = Unknown ]; then
      id="$(awk -v m="$mpath" '$1==m {print $2}' <<<"$overrides")"
    fi
    if [ -z "$id" ]; then
      echo "notices: no license id for Go module $mpath $ver; add it to overrides in $0" >&2; return 1
    fi
    case " $nonotice " in *" $id "*) continue ;; esac
    # Module-root files, else the file go-licenses found for a package of the module.
    local files=()
    for f in "$dir"/LICEN[CS]E* "$dir"/COPYING* "$dir"/UNLICENSE* "$dir"/NOTICE* "$dir"/PATENTS*; do
      [ -f "$f" ] && files+=("$f")
    done
    if [ "${#files[@]}" -eq 0 ]; then
      while IFS= read -r f; do [ -n "$f" ] && files+=("$f"); done < <(
        awk -F'\t' -v d="$dir/" 'index($4, d)==1 {print $4}' "$tmp/spdx" | sort -u)
    fi
    if [ "${#files[@]}" -eq 0 ]; then
      echo "notices: no license file for Go module $mpath $ver ($id)" >&2; return 1
    fi
    printf '\n### %s %s\n\nLicense: %s\n' "$mpath" "$ver" "$id"
    # Files are listed sorted; duplicates removed.
    printf '%s\n' "${files[@]}" | sort -u | while IFS= read -r f; do
      name="${f#"$dir"/}"
      printf '\nFile: `%s`\n\n~~~~~~~~\n' "$name"
      tr -d '\r' <"$f"
      [ -z "$(tail -c1 "$f")" ] || printf '\n'
      printf '~~~~~~~~\n'
    done
    shown=$((shown+1))
  done <"$tmp/mods"
}

# ---------------------------------------------------------------- Rust
emit_rust() {
  ( cd "$root/bellu-scan" &&
    cargo about generate --locked \
      --config "$here/about.toml" \
      --manifest-path crates/bellu-scan-cli/Cargo.toml \
      "$here/about.hbs" )
}

# ---------------------------------------------------------------- JavaScript
# pnpm lists production dependencies only; a workspace with none has nothing to ship.
emit_js() {
  local pkgs
  pkgs="$(find "$root/web" -name node_modules -prune -o -name package.json -print | sort)"
  if ! grep -lE '"(dependencies|optionalDependencies)"' $pkgs >/dev/null 2>&1; then
    printf '\nNo JavaScript package ships in the Bellu_App bundle: no package under `web/` declares a production dependency.\n'
    return 0
  fi
  need pnpm "Install pnpm (see web/package.json packageManager)."
  ( cd "$root/web" && pnpm install --frozen-lockfile --ignore-scripts >/dev/null &&
    pnpm licenses list --prod --json ) >"$tmp/js.json"
  # JSON: { "<license>": [ { name, versions[], paths[] } ] }. Word-for-word text comes from the
  # LICENSE/NOTICE files in each package directory. Not exercised yet (no production deps).
  need jq "Install jq."
  jq -r 'to_entries[] | .key as $l | .value[] | [.name, (.versions|join(",")), $l, .paths[0]] | @tsv' "$tmp/js.json" |
    sort | while IFS=$'\t' read -r name ver lic dir; do
      case "$lic" in CC0-1.0|0BSD|Unlicense) continue ;; esac
      printf '\n### %s %s\n\nLicense: %s\n' "$name" "$ver" "$lic"
      for f in "$dir"/LICEN[CS]E* "$dir"/COPYING* "$dir"/NOTICE*; do
        [ -f "$f" ] || continue
        printf '\nFile: `%s`\n\n~~~~~~~~\n' "${f#"$dir"/}"
        tr -d '\r' <"$f"
        [ -z "$(tail -c1 "$f")" ] || printf '\n'
        printf '~~~~~~~~\n'
      done
    done
}

{
  cat <<'EOF'
# Third-party notices

This file holds the license notices of the third-party dependencies that ship in Bellu Code.
It is generated by `tools/notices/gen.sh`; do not edit it by hand. Continuous integration
regenerates it and fails when it differs from the committed file.

A dependency appears here when it ships as source code or a binary and its license requires
a notice. Dependencies under a public-domain dedication (CC0-1.0, 0BSD, Unlicense) and
components that only build, test or lint the project do not appear.

## Go (`bellu` binary)

Packages reachable from `./cmd/bellu` on linux, darwin and windows with `CGO_ENABLED=0`.
EOF
  emit_go
  printf '\n## Rust (`bellu-scan` binary)\n'
  emit_rust
  printf '\n## JavaScript (Bellu_App bundle)\n'
  emit_js
} >"$tmp/out.md"

if [ -n "$check" ]; then
  if [ ! -f "$out" ] || ! diff -u "$out" "$tmp/out.md" >"$tmp/diff"; then
    echo "THIRD_PARTY_NOTICES.md is out of date. Run tools/notices/gen.sh and commit the result." >&2
    head -n 80 "$tmp/diff" >&2 || true
    exit 1
  fi
  echo "THIRD_PARTY_NOTICES.md is up to date"
else
  cp "$tmp/out.md" "$out"
  echo "wrote ${out#"$root"/}"
fi
