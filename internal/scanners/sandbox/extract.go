// Package sandbox prepares and spawns the bellu-scan child process: binary
// extraction and verification, environment and argument hygiene, and the
// egress allow-list proxy (Req 32.1-32.3, 32.15-32.18).
package sandbox

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BinaryName is the file name of the extracted binary.
const BinaryName = "bellu-scan"

// ErrNoEmbedded means this bellud build carries no bellu-scan binary.
var ErrNoEmbedded = errors.New("sandbox: no embedded bellu-scan binary")

// ErrDigestMismatch means the bytes do not match the expected SHA-256.
var ErrDigestMismatch = errors.New("sandbox: bellu-scan binary digest mismatch")

// Embedded returns the binary bundled into bellud (build tag belluscan_embed)
// and its expected hex SHA-256. ok is false when nothing is bundled.
func Embedded() (bin []byte, sha string, ok bool) { return embeddedBinary() }

// VerifySHA256 checks data against a hex digest in constant time.
func VerifySHA256(data []byte, wantHex string) error {
	want, err := hex.DecodeString(strings.TrimSpace(strings.ToLower(wantHex)))
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("%w: malformed expected digest", ErrDigestMismatch)
	}
	got := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(got[:], want) != 1 {
		return ErrDigestMismatch
	}
	return nil
}

// Extract verifies data and writes it as <parent>/bellu-scan-<sha8>/bellu-scan.
// The directory is created 0700 and the file 0500. An existing extraction whose
// content still matches is reused; a tampered one is replaced. parent must be a
// directory owned by bellud (its data dir), not a shared temp dir.
func Extract(parent string, data []byte, wantHex string) (string, error) {
	if err := VerifySHA256(data, wantHex); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, "bin-"+strings.ToLower(wantHex)[:16])
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	// Mkdir honours umask and an existing dir may be wider: force 0700, and
	// refuse a symlink or foreign-owned directory.
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("sandbox: %s is not a plain directory", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, BinaryName)
	if cur, err := os.ReadFile(dst); err == nil && VerifySHA256(cur, wantHex) == nil {
		if fi, err := os.Stat(dst); err == nil && fi.Mode().Perm() == 0o500 {
			return dst, nil
		}
		if err := os.Chmod(dst, 0o500); err == nil {
			return dst, nil
		}
	}
	tmp, err := os.CreateTemp(dir, ".extract-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o500); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	return dst, nil
}

// Resolve returns the binary to run: the configured path (verified when
// wantHex is set), else the bundled copy extracted under dataDir. Any failure
// means the scanner is unavailable, never a bellud crash (Req 32.14).
func Resolve(configured, wantHex, dataDir string) (string, error) {
	if configured != "" {
		fi, err := os.Stat(configured)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
			return "", fmt.Errorf("sandbox: configured binary %q is not an executable file", configured)
		}
		if wantHex != "" {
			data, err := os.ReadFile(configured)
			if err != nil {
				return "", err
			}
			if err := VerifySHA256(data, wantHex); err != nil {
				return "", err
			}
		}
		return configured, nil
	}
	bin, sum, ok := Embedded()
	if !ok {
		return "", ErrNoEmbedded
	}
	return Extract(filepath.Join(dataDir, "run"), bin, sum)
}
