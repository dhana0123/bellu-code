package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/proc"
)

// InstallTimeout bounds each download.
const InstallTimeout = 5 * time.Minute

const maxArchive = 512 << 20

// binaries are the files an archive may carry, without the platform suffix.
var binaries = []string{"bellu", "bellu-scan"}

// InstallError is returned when the update fails. Artifact names the archive.
type InstallError struct {
	Artifact string
	Msg      string
}

func (e *InstallError) Error() string {
	if e.Artifact == "" {
		return "update failed: " + e.Msg
	}
	return fmt.Sprintf("update failed for %s: %s", e.Artifact, e.Msg)
}

// Target returns the release target name for a Go OS and architecture, for
// example "linux-x64", matching install.sh and install.ps1. ok is false for
// hosts that have no release artifact.
func Target(goos, goarch string) (string, bool) {
	var arch string
	switch goarch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "arm64"
	default:
		return "", false
	}
	t := goos + "-" + arch
	switch t {
	case "linux-x64", "linux-arm64", "darwin-x64", "darwin-arm64", "windows-x64":
		return t, true
	}
	return "", false
}

// ArchiveName is the artifact file name for version (without "v") and target.
func ArchiveName(version, target string) string {
	ext := "tar.gz"
	if strings.HasPrefix(target, "windows-") {
		ext = "zip"
	}
	return fmt.Sprintf("bellu-%s-%s.%s", version, target, ext)
}

// ReleaseBase is the folder that holds the artifacts and SHA256SUMS of
// version: <release>/download/v<version>.
func ReleaseBase(release, version string) string {
	return strings.TrimRight(strings.TrimSpace(release), "/") + "/download/v" + strings.TrimPrefix(version, "v")
}

// InstallOptions configures Install.
type InstallOptions struct {
	// Release is the resolved endpoints.release URL.
	Release string
	// Version is the version to install, with or without a leading "v".
	Version string
	// Dir is the install folder, the folder of the running binary.
	Dir string
	// GOOS and GOARCH default to the host.
	GOOS, GOARCH string
	// Client performs the downloads; nil uses a client with InstallTimeout.
	Client *http.Client
	// Verify runs the new binary and returns the version it reports. Nil runs
	// "<dir>/bellu version".
	Verify func(binary string) (string, error)
}

// Install downloads the archive of o.Version for the host, verifies it against
// SHA256SUMS, and replaces the binaries in o.Dir. Nothing in o.Dir changes
// unless the checksum matches. The previous binary is kept as bellu.old while
// the new one is verified and restored when the replacement fails.
func Install(ctx context.Context, o InstallOptions) error {
	goos, goarch := o.GOOS, o.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	version := strings.TrimPrefix(strings.TrimSpace(o.Version), "v")
	if _, ok := Canonical(version); !ok {
		return &InstallError{Msg: fmt.Sprintf("version %q is not a semantic version", o.Version)}
	}
	target, ok := Target(goos, goarch)
	if !ok {
		return &InstallError{Msg: fmt.Sprintf("unsupported target %s/%s", goos, goarch)}
	}
	archive := ArchiveName(version, target)
	if strings.TrimSpace(o.Release) == "" {
		return &InstallError{Artifact: archive, Msg: "endpoints.release is not set"}
	}
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: InstallTimeout}
	}
	base := ReleaseBase(o.Release, version)

	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return &InstallError{Artifact: archive, Msg: err.Error()}
	}
	work, err := os.MkdirTemp(o.Dir, ".bellu-update-")
	if err != nil {
		return &InstallError{Artifact: archive, Msg: err.Error()}
	}
	defer os.RemoveAll(work)

	archivePath := filepath.Join(work, archive)
	if err := download(ctx, client, base+"/"+archive, archivePath); err != nil {
		return &InstallError{Artifact: archive, Msg: "download failed: " + err.Error()}
	}
	sums, err := fetch(ctx, client, base+"/SHA256SUMS")
	if err != nil {
		os.Remove(archivePath)
		return &InstallError{Artifact: archive, Msg: "checksum file not available: " + err.Error()}
	}
	want, ok := lookupSum(sums, archive)
	if !ok {
		os.Remove(archivePath)
		return &InstallError{Artifact: archive, Msg: "no published checksum"}
	}
	got, err := fileSum(archivePath)
	if err != nil {
		os.Remove(archivePath)
		return &InstallError{Artifact: archive, Msg: err.Error()}
	}
	if !strings.EqualFold(got, want) {
		os.Remove(archivePath)
		return &InstallError{Artifact: archive, Msg: fmt.Sprintf("checksum mismatch (expected %s, got %s)", want, got)}
	}

	exe := ""
	if goos == "windows" {
		exe = ".exe"
	}
	extracted, err := extract(archivePath, work, exe)
	if err != nil {
		return &InstallError{Artifact: archive, Msg: "could not extract: " + err.Error()}
	}
	if _, ok := extracted["bellu"+exe]; !ok {
		return &InstallError{Artifact: archive, Msg: "archive does not contain bellu" + exe}
	}

	verify := o.Verify
	if verify == nil {
		verify = runVersion
	}
	if err := replace(o.Dir, extracted, "bellu"+exe, verify, version); err != nil {
		return &InstallError{Artifact: archive, Msg: "replacing the installed version failed: " + err.Error()}
	}
	return nil
}

// replace moves each extracted file into dir, keeping the previous file as
// <name>.old. When any step or the version check fails, every file moved so
// far is restored.
func replace(dir string, files map[string]string, main string, verify func(string) (string, error), version string) error {
	type moved struct{ name, old string }
	var done []moved
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			m := done[i]
			dst := filepath.Join(dir, m.name)
			os.Remove(dst)
			if m.old != "" {
				_ = os.Rename(m.old, dst)
			}
		}
	}
	for name, src := range files {
		dst := filepath.Join(dir, name)
		old := ""
		if _, err := os.Lstat(dst); err == nil {
			old = dst + ".old"
			os.Remove(old)
			if err := os.Rename(dst, old); err != nil {
				rollback()
				return err
			}
		}
		done = append(done, moved{name, old})
		if err := os.Chmod(src, 0o755); err != nil {
			rollback()
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			rollback()
			return err
		}
	}
	reported, err := verify(filepath.Join(dir, main))
	if err != nil {
		rollback()
		return fmt.Errorf("the new binary does not run: %w", err)
	}
	if !strings.Contains(reported, version) {
		rollback()
		return fmt.Errorf("the new binary reports version %q, expected %s", strings.TrimSpace(reported), version)
	}
	return nil
}

func runVersion(binary string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "version")
	proc.Hide(cmd)
	out, err := cmd.Output()
	return string(out), err
}

// CleanupOld removes the bellu.old files a previous update left in dir. It is
// called at start and ignores errors (a running old binary may still be locked
// on Windows; the next start retries).
func CleanupOld(dir string) {
	for _, b := range binaries {
		for _, ext := range []string{"", ".exe"} {
			os.Remove(filepath.Join(dir, b+ext+".old"))
		}
	}
}

func fetch(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBody))
}

func download(ctx context.Context, c *http.Client, url, path string) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return err
	}
	if n > maxArchive {
		return errors.New("archive is too large")
	}
	return nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// lookupSum finds the checksum of file in sha256sum output
// ("<hex>  <name>" or "<hex> *<name>").
func lookupSum(sums []byte, file string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		if strings.TrimPrefix(f[1], "*") == file && len(f[0]) == 64 {
			return f[0], true
		}
	}
	return "", false
}

// extract writes the known binaries of the archive into dir/x and returns
// name -> path. Other entries are ignored, so a crafted path cannot escape.
func extract(archive, dir, exe string) (map[string]string, error) {
	out := filepath.Join(dir, "x")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, b := range binaries {
		want[b+exe] = true
	}
	files := map[string]string{}
	save := func(name string, r io.Reader) error {
		p := filepath.Join(out, name)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, io.LimitReader(r, maxArchive)); err != nil {
			f.Close()
			return err
		}
		files[name] = p
		return f.Close()
	}
	if strings.HasSuffix(archive, ".zip") {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		for _, zf := range zr.File {
			name := filepath.Base(filepath.FromSlash(zf.Name))
			if zf.FileInfo().IsDir() || !want[name] {
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				return nil, err
			}
			err = save(name, rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
		}
		return files, nil
	}
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		name := filepath.Base(filepath.FromSlash(h.Name))
		if h.Typeflag != tar.TypeReg || !want[name] {
			continue
		}
		if err := save(name, tr); err != nil {
			return nil, err
		}
	}
}
