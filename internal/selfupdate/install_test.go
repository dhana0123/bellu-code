package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testVersion = "1.2.3"

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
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

// release serves the archive and a SHA256SUMS body built by sums(archiveBytes).
func release(t *testing.T, archive []byte, sums func([]byte) (string, bool)) *httptest.Server {
	t.Helper()
	name := ArchiveName(testVersion, "linux-x64")
	base := "/download/v" + testVersion + "/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base + name:
			w.Write(archive)
		case base + "SHA256SUMS":
			body, ok := sums(archive)
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func goodSums(a []byte) (string, bool) {
	h := sha256.Sum256(a)
	return hex.EncodeToString(h[:]) + "  " + ArchiveName(testVersion, "linux-x64") + "\n", true
}

func opts(srv *httptest.Server, dir string, verify func(string) (string, error)) InstallOptions {
	return InstallOptions{Release: srv.URL, Version: "v" + testVersion, Dir: dir, GOOS: "linux", GOARCH: "amd64", Client: srv.Client(), Verify: verify}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newDir(t *testing.T) string {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bellu"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func okVerify(string) (string, error) { return "bellu " + testVersion, nil }

func assertUntouched(t *testing.T, dir string) {
	t.Helper()
	if got := read(t, filepath.Join(dir, "bellu")); got != "old" {
		t.Fatalf("bellu = %q, want old", got)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "bellu" {
			t.Fatalf("unexpected leftover %q", e.Name())
		}
	}
}

func TestInstallGoodChecksum(t *testing.T) {
	arch := makeTarGz(t, map[string]string{"bellu": "new", "bellu-scan": "scan", "README": "ignored"})
	srv := release(t, arch, goodSums)
	dir := newDir(t)
	if err := Install(context.Background(), opts(srv, dir, okVerify)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "bellu")); got != "new" {
		t.Fatalf("bellu = %q", got)
	}
	if got := read(t, filepath.Join(dir, "bellu-scan")); got != "scan" {
		t.Fatalf("bellu-scan = %q", got)
	}
	if got := read(t, filepath.Join(dir, "bellu.old")); got != "old" {
		t.Fatalf("bellu.old = %q", got)
	}
	CleanupOld(dir)
	if _, err := os.Stat(filepath.Join(dir, "bellu.old")); !os.IsNotExist(err) {
		t.Fatal("CleanupOld left bellu.old")
	}
}

func TestInstallBadChecksum(t *testing.T) {
	arch := makeTarGz(t, map[string]string{"bellu": "new"})
	srv := release(t, arch, func([]byte) (string, bool) {
		return strings.Repeat("0", 64) + "  " + ArchiveName(testVersion, "linux-x64") + "\n", true
	})
	dir := newDir(t)
	err := Install(context.Background(), opts(srv, dir, okVerify))
	var ie *InstallError
	if !errors.As(err, &ie) || !strings.Contains(ie.Msg, "checksum mismatch") {
		t.Fatalf("err = %v", err)
	}
	assertUntouched(t, dir)
}

func TestInstallMissingChecksum(t *testing.T) {
	arch := makeTarGz(t, map[string]string{"bellu": "new"})
	cases := map[string]func([]byte) (string, bool){
		"no SHA256SUMS file": func([]byte) (string, bool) { return "", false },
		"archive not listed": func([]byte) (string, bool) {
			return strings.Repeat("a", 64) + "  other.tar.gz\n", true
		},
	}
	for name, sums := range cases {
		t.Run(name, func(t *testing.T) {
			srv := release(t, arch, sums)
			dir := newDir(t)
			err := Install(context.Background(), opts(srv, dir, okVerify))
			var ie *InstallError
			if !errors.As(err, &ie) {
				t.Fatalf("err = %v", err)
			}
			assertUntouched(t, dir)
		})
	}
}

func TestInstallReplaceFailureRestoresOldBinary(t *testing.T) {
	arch := makeTarGz(t, map[string]string{"bellu": "new", "bellu-scan": "scan"})
	srv := release(t, arch, goodSums)
	for name, verify := range map[string]func(string) (string, error){
		"does not run":  func(string) (string, error) { return "", errors.New("exec format error") },
		"wrong version": func(string) (string, error) { return "bellu 9.9.9", nil },
	} {
		t.Run(name, func(t *testing.T) {
			dir := newDir(t)
			err := Install(context.Background(), opts(srv, dir, verify))
			var ie *InstallError
			if !errors.As(err, &ie) || !strings.Contains(ie.Msg, "replacing the installed version failed") {
				t.Fatalf("err = %v", err)
			}
			if got := read(t, filepath.Join(dir, "bellu")); got != "old" {
				t.Fatalf("bellu = %q, want old restored", got)
			}
			if _, err := os.Stat(filepath.Join(dir, "bellu-scan")); !os.IsNotExist(err) {
				t.Fatal("bellu-scan was not rolled back")
			}
		})
	}
}

func TestInstallDownloadFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	dir := newDir(t)
	err := Install(context.Background(), opts(srv, dir, okVerify))
	var ie *InstallError
	if !errors.As(err, &ie) || !strings.Contains(ie.Msg, "download failed") {
		t.Fatalf("err = %v", err)
	}
	assertUntouched(t, dir)
}
