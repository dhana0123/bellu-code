// Package installscript tests install.sh against a local HTTP release server.
package installscript

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const version = "1.2.3"

type fixture struct {
	t        *testing.T
	srv      *httptest.Server
	files    map[string][]byte // path -> body; missing path => 404
	installs string
	shims    string
}

func needTools(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh needs a POSIX shell")
	}
	for _, tool := range []string{"sh", "curl", "tar", "mktemp", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	if _, err := exec.LookPath("sha256sum"); err != nil {
		if _, err := exec.LookPath("shasum"); err != nil {
			t.Skip("no sha256 tool available")
		}
	}
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// newFixture starts a server that serves files from f.files under /download/v<version>/.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	needTools(t)
	f := &fixture{t: t, files: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := f.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.srv.Close)
	root := t.TempDir()
	f.installs = filepath.Join(root, "home", ".bellu", "bin")
	f.shims = filepath.Join(root, "shims")
	if err := os.MkdirAll(f.shims, 0o755); err != nil {
		t.Fatal(err)
	}
	// uname shim so the target mapping is tested independent of the host.
	shim := "#!/bin/sh\ncase \"$1\" in -s) echo \"$FAKE_OS\" ;; -m) echo \"$FAKE_ARCH\" ;; *) echo \"$FAKE_OS\" ;; esac\n"
	if err := os.WriteFile(filepath.Join(f.shims, "uname"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) publish(target string, archive []byte, sums string) {
	name := fmt.Sprintf("bellu-%s-%s.tar.gz", version, target)
	prefix := "/download/v" + version + "/"
	if archive != nil {
		f.files[prefix+name] = archive
	}
	if sums != "" {
		f.files[prefix+"SHA256SUMS"] = []byte(sums)
	}
}

func (f *fixture) run(osName, arch string, args ...string) (string, int) {
	f.t.Helper()
	script, err := filepath.Abs("../../install.sh")
	if err != nil {
		f.t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Env = []string{
		"PATH=" + f.shims + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + filepath.Dir(filepath.Dir(f.installs)),
		"TMPDIR=" + f.t.TempDir(),
		"BELLU_RELEASE_URL=" + f.srv.URL + "/",
		"BELLU_VERSION=" + version,
		"BELLU_INSTALL_DIR=" + f.installs,
		"FAKE_OS=" + osName,
		"FAKE_ARCH=" + arch,
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	return string(out), code
}

func (f *fixture) assertNothingInstalled() {
	f.t.Helper()
	if _, err := os.Stat(f.installs); !os.IsNotExist(err) {
		entries, _ := os.ReadDir(f.installs)
		f.t.Fatalf("install dir should not exist after failure (stat err=%v, entries=%v)", err, entries)
	}
}

func goodArchive(t *testing.T) []byte {
	return tarGz(t, map[string]string{"bellu": "#!/bin/sh\necho bellu\n", "bellu-scan": "scan"})
}

func TestGoodChecksumInstalls(t *testing.T) {
	f := newFixture(t)
	a := goodArchive(t)
	name := "bellu-" + version + "-linux-x64.tar.gz"
	f.publish("linux-x64", a, sum(a)+"  "+name+"\n"+strings.Repeat("0", 64)+"  other.tar.gz\n")
	out, code := f.run("Linux", "x86_64")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, bin := range []string{"bellu", "bellu-scan"} {
		st, err := os.Stat(filepath.Join(f.installs, bin))
		if err != nil {
			t.Fatalf("%s not installed: %v\n%s", bin, err, out)
		}
		if st.Mode()&0o111 == 0 {
			t.Fatalf("%s is not executable", bin)
		}
	}
	entries, _ := os.ReadDir(f.installs)
	if len(entries) != 2 {
		t.Fatalf("unexpected leftovers in install dir: %v", entries)
	}
}

func TestTargetMapping(t *testing.T) {
	cases := []struct{ os, arch, target string }{
		{"Linux", "x86_64", "linux-x64"},
		{"Linux", "aarch64", "linux-arm64"},
		{"Linux", "amd64", "linux-x64"},
	}
	for _, c := range cases {
		t.Run(c.target+"/"+c.arch, func(t *testing.T) {
			f := newFixture(t)
			a := goodArchive(t)
			f.publish(c.target, a, sum(a)+"  bellu-"+version+"-"+c.target+".tar.gz\n")
			out, code := f.run(c.os, c.arch)
			if code != 0 || !strings.Contains(out, "("+c.target+")") {
				t.Fatalf("exit %d, want install for %s: %s", code, c.target, out)
			}
		})
	}
}

func TestDarwinTargetsRequestExpectedArchive(t *testing.T) {
	// Darwin is only checked up to the download: the archive is absent, so the
	// request path shows which target was chosen. (sysctl is absent or reports
	// no Rosetta on the test host, so x86_64 stays x64.)
	for arch, want := range map[string]string{"arm64": "darwin-arm64", "x86_64": "darwin-x64"} {
		t.Run(want, func(t *testing.T) {
			f := newFixture(t)
			out, code := f.run("Darwin", arch)
			if code == 0 || !strings.Contains(out, "bellu-"+version+"-"+want+".tar.gz") {
				t.Fatalf("exit %d, want failed download of %s: %s", code, want, out)
			}
			f.assertNothingInstalled()
		})
	}
}

func TestBadChecksumInstallsNothing(t *testing.T) {
	f := newFixture(t)
	a := goodArchive(t)
	name := "bellu-" + version + "-linux-x64.tar.gz"
	f.publish("linux-x64", a, strings.Repeat("a", 64)+"  "+name+"\n")
	out, code := f.run("Linux", "x86_64")
	if code == 0 || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("exit %d, want checksum mismatch: %s", code, out)
	}
	f.assertNothingInstalled()
}

func TestBadChecksumLeavesExistingInstallUntouched(t *testing.T) {
	f := newFixture(t)
	if err := os.MkdirAll(f.installs, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(f.installs, "bellu")
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := goodArchive(t)
	f.publish("linux-x64", a, strings.Repeat("b", 64)+"  bellu-"+version+"-linux-x64.tar.gz\n")
	if _, code := f.run("Linux", "x86_64"); code == 0 {
		t.Fatal("want non-zero exit")
	}
	got, _ := os.ReadFile(old)
	if string(got) != "old" {
		t.Fatalf("existing binary changed: %q", got)
	}
}

func TestMissingChecksumEntryInstallsNothing(t *testing.T) {
	f := newFixture(t)
	f.publish("linux-x64", goodArchive(t), strings.Repeat("c", 64)+"  something-else.tar.gz\n")
	out, code := f.run("Linux", "x86_64")
	if code == 0 || !strings.Contains(out, "no entry") {
		t.Fatalf("exit %d, want missing entry error: %s", code, out)
	}
	f.assertNothingInstalled()
}

func TestFailedDownloadInstallsNothing(t *testing.T) {
	t.Run("archive 404", func(t *testing.T) {
		f := newFixture(t)
		f.publish("linux-x64", nil, strings.Repeat("d", 64)+"  x\n")
		out, code := f.run("Linux", "x86_64")
		if code == 0 || !strings.Contains(out, "download failed") {
			t.Fatalf("exit %d: %s", code, out)
		}
		f.assertNothingInstalled()
	})
	t.Run("SHA256SUMS 404", func(t *testing.T) {
		f := newFixture(t)
		f.publish("linux-x64", goodArchive(t), "")
		out, code := f.run("Linux", "x86_64")
		if code == 0 || !strings.Contains(out, "SHA256SUMS") {
			t.Fatalf("exit %d: %s", code, out)
		}
		f.assertNothingInstalled()
	})
	t.Run("server down", func(t *testing.T) {
		f := newFixture(t)
		f.srv.Close()
		out, code := f.run("Linux", "x86_64")
		if code == 0 || !strings.Contains(out, "download failed") {
			t.Fatalf("exit %d: %s", code, out)
		}
		f.assertNothingInstalled()
	})
}

func TestUnsupportedTargetExitsNonZero(t *testing.T) {
	cases := []struct{ os, arch, want string }{
		{"FreeBSD", "x86_64", "unsupported operating system"},
		{"Linux", "mips", "unsupported architecture"},
		{"Linux", "i686", "unsupported architecture"},
		{"Darwin", "ppc", "unsupported architecture"},
	}
	for _, c := range cases {
		t.Run(c.os+"-"+c.arch, func(t *testing.T) {
			f := newFixture(t)
			var hits int
			orig := f.srv.Config.Handler
			f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				orig.ServeHTTP(w, r)
			})
			out, code := f.run(c.os, c.arch)
			if code == 0 || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %q: %s", code, c.want, out)
			}
			if hits != 0 {
				t.Fatalf("script contacted the server %d times for an unsupported target", hits)
			}
			f.assertNothingInstalled()
		})
	}
}

func TestInvalidVersionRejected(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("Linux", "x86_64", "--version", "1.0/../x")
	if code == 0 || !strings.Contains(out, "invalid version") {
		t.Fatalf("exit %d: %s", code, out)
	}
	f.assertNothingInstalled()
}

// install.ps1 cannot be exercised without PowerShell; run a parse check when it exists.
func TestInstallPs1Parses(t *testing.T) {
	ps, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell (pwsh) is not installed; install.ps1 was not tested")
	}
	script, _ := filepath.Abs("../../install.ps1")
	// With -Command, trailing arguments are appended to the command text and never reach $args, so the path
	// travels in an environment variable instead.
	cmd := exec.Command(ps, "-NoProfile", "-Command",
		"$e=$null; [void][System.Management.Automation.Language.Parser]::ParseFile($env:BELLU_INSTALL_PS1,[ref]$null,[ref]$e); if($e.Count){$e|Out-String; exit 1}")
	cmd.Env = append(os.Environ(), "BELLU_INSTALL_PS1="+script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("parse errors: %s", out)
	}
}
