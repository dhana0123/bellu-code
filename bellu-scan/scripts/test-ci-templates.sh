#!/bin/sh
# Tests the CI templates in ci-templates/ (Req 35.3):
#   - each template runs the same scan command (`--format sarif`, `--output`, `--fail-on`)
#   - each template checks the archive against SHA256SUMS before it unpacks it
#   - the YAML templates parse (when python3 with PyYAML is present)
#   - the install steps of every template work end to end against a local fake release
#     (good archive installs; a tampered archive stops before anything is unpacked)
#   - the scan command of the templates runs; with BELLU_SCAN_BIN set it runs the real binary
#     on a small fixture and checks the SARIF file and the exit code
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T="$ROOT/ci-templates"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/bellu-scan-ci-templates.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM
fail() { echo "FAIL: $*" >&2; exit 1; }
SCAN='--format sarif --output bellu-scan.sarif --fail-on'
for f in github-actions.yml gitlab-ci.yml Jenkinsfile; do
	[ -f "$T/$f" ] || fail "missing template $f"
	grep -q -- "$SCAN" "$T/$f" || fail "$f: scan command differs from '$SCAN'"
	grep -q 'sha256sum --check --ignore-missing SHA256SUMS' "$T/$f" || fail "$f: archive is not checked against SHA256SUMS"
	# The checksum check must come before the unpack.
	c=$(grep -n 'sha256sum --check' "$T/$f" | head -1 | cut -d: -f1)
	u=$(grep -n 'tar -xzf' "$T/$f" | head -1 | cut -d: -f1)
	[ "$c" -lt "$u" ] || fail "$f: unpack comes before the checksum check"
	if grep -q 'curl[^|]*|[ ]*\(ba\)\?sh' "$T/$f"; then fail "$f: pipes a download into a shell"; fi
	if grep -q "$(printf '\t')" "$T/$f"; then fail "$f: contains a tab"; fi
	grep -q 'FAIL_ON' "$T/$f" || fail "$f: no FAIL_ON setting"
done
if python3 -c 'import yaml' 2>/dev/null; then
	for f in github-actions.yml gitlab-ci.yml; do
		python3 -c 'import sys,yaml; yaml.safe_load(open(sys.argv[1]))' "$T/$f" || fail "$f: not valid YAML"
	done
	echo "yaml: parsed"
else
	echo "notice: PyYAML not available, YAML syntax not parsed"
fi
# Jenkins: balanced braces outside strings is a cheap structure check.
o=$(tr -cd '{' <"$T/Jenkinsfile" | wc -c)
c=$(tr -cd '}' <"$T/Jenkinsfile" | wc -c)
# `${VAR}` inside the shell blocks has equal braces, so the counts must match.
[ "$o" -eq "$c" ] || fail "Jenkinsfile: unbalanced braces ($o open, $c close)"
grep -q "^pipeline {" "$T/Jenkinsfile" || fail "Jenkinsfile: no pipeline block"
# --- fake release: a stub binary that writes a SARIF file and exits 1 ---
VERSION=9.9.9
TARGET=x86_64-unknown-linux-gnu
name="bellu-scan-$VERSION-$TARGET"
rel="$tmp/release/v$VERSION"
mkdir -p "$rel" "$tmp/stage/$name"
cat >"$tmp/stage/$name/bellu-scan" <<'S'
#!/bin/sh
out=""
while [ $# -gt 0 ]; do
	[ "$1" = "--output" ] && out=$2
	shift
done
printf '{"version":"2.1.0","runs":[]}\n' >"$out"
exit 1
S
chmod +x "$tmp/stage/$name/bellu-scan"
(cd "$tmp/stage" && tar -czf "$rel/$name.tar.gz" "$name")
(cd "$rel" && sha256sum "$name.tar.gz" >SHA256SUMS)
# Lines of a template from the line that matches $2 up to, not including, the line that
# matches $3 (both are basic regular expressions).
block() { sed -n "/$2/,/$3/p" "$1" | sed '$d'; }
run_install() { # $1 = script file, rest = environment for the script
	script=$1
	shift
	env "$@" VERSION="$VERSION" TARGET="$TARGET" RELEASE_URL="file://$tmp/release" sh "$script"
}
# GitHub Actions: the body after `run: |` of the install step.
mkdir -p "$tmp/gh/runner"
block "$T/github-actions.yml" 'name: Install bellu-scan' 'name: Scan' | sed '1,2d' >"$tmp/gh/install.sh"
: >"$tmp/gh/path"
run_install "$tmp/gh/install.sh" RUNNER_TEMP="$tmp/gh/runner" GITHUB_PATH="$tmp/gh/path" >/dev/null 2>&1 || fail "github-actions: install failed on a good release"
[ -x "$tmp/gh/runner/bellu-scan/$name/bellu-scan" ] || fail "github-actions: binary not installed"
grep -q "$name" "$tmp/gh/path" || fail "github-actions: PATH entry not written"
# GitLab CI: the `- |` block of before_script.
mkdir -p "$tmp/gl"
block "$T/gitlab-ci.yml" '^    - |' '^  script:' | sed '1d' >"$tmp/gl/install.sh"
sed -i 's#/opt/bellu-scan#'"$tmp"'/gl/opt#g; s#/usr/local/bin/bellu-scan#'"$tmp"'/gl/bin-link#; s#cd "\$CI_PROJECT_DIR"#cd "$tmp"#' "$tmp/gl/install.sh"
run_install "$tmp/gl/install.sh" tmp="$tmp" >/dev/null 2>&1 || fail "gitlab-ci: install failed on a good release"
[ -x "$tmp/gl/bin-link" ] || fail "gitlab-ci: binary not installed"
# Jenkins: the shell block of the install stage.
mkdir -p "$tmp/jk/ws"
block "$T/Jenkinsfile" "stage('Install bellu-scan')" "stage('Scan')" | awk "/'''/{n++; next} n==1" >"$tmp/jk/install.sh"
run_install "$tmp/jk/install.sh" WORKSPACE="$tmp/jk/ws" >/dev/null 2>&1 || fail "jenkins: install failed on a good release"
[ -x "$tmp/jk/ws@tmp/bellu-scan-bin/$name/bellu-scan" ] || fail "jenkins: binary not installed"
# A tampered archive must stop the install before the unpack.
printf x >>"$rel/$name.tar.gz"
rm -rf "$tmp/gh/runner/bellu-scan" "$tmp/jk/ws@tmp"
if run_install "$tmp/gh/install.sh" RUNNER_TEMP="$tmp/gh/runner" GITHUB_PATH="$tmp/gh/path" >/dev/null 2>&1; then fail "github-actions: tampered archive accepted"; fi
[ ! -e "$tmp/gh/runner/bellu-scan/$name" ] || fail "github-actions: tampered archive was unpacked"
if run_install "$tmp/jk/install.sh" WORKSPACE="$tmp/jk/ws" >/dev/null 2>&1; then fail "jenkins: tampered archive accepted"; fi
[ ! -e "$tmp/jk/ws@tmp/bellu-scan-bin/$name" ] || fail "jenkins: tampered archive was unpacked"
# --- the scan command ---
# The scan line of the GitHub template, with the stub or the real binary first.
line=$(grep -- "$SCAN" "$T/github-actions.yml" | head -1 | sed 's/^ *run: *//')
case "$line" in bellu-scan\ *) ;; *) fail "github-actions: scan line does not start with bellu-scan: $line" ;; esac
mkdir -p "$tmp/scan/bin" "$tmp/scan/work"
if [ -n "${BELLU_SCAN_BIN:-}" ]; then
	cp "$BELLU_SCAN_BIN" "$tmp/scan/bin/bellu-scan"
	cp -R "$ROOT/testdata/secrets/." "$tmp/scan/work/"
	want=1
else
	cp "$tmp/stage/$name/bellu-scan" "$tmp/scan/bin/bellu-scan"
	echo "notice: BELLU_SCAN_BIN not set, scan command checked with a stub binary"
	want=1
fi
set +e
(cd "$tmp/scan/work" && PATH="$tmp/scan/bin:$PATH" FAIL_ON=high sh -c "$line") >/dev/null 2>&1
code=$?
set -e
[ "$code" -eq "$want" ] || fail "scan command exited $code, expected $want"
[ -s "$tmp/scan/work/bellu-scan.sarif" ] || fail "scan command wrote no SARIF file"
grep -q '"version"[ ]*:[ ]*"2.1.0"' "$tmp/scan/work/bellu-scan.sarif" || fail "SARIF file has no version 2.1.0"
echo "ci template tests passed"
