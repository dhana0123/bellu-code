package codescan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/secretscan"
)

// DigestInput is everything besides the repository files that feeds the
// skip-unchanged digest.
type DigestInput struct {
	FoxguardVersion string
	MaxFileBytes    int64
	// VerifierModel and VerifierPromptVersion identify the verifier
	// configuration. Both are empty when the verifier is disabled.
	VerifierModel         string
	VerifierPromptVersion string
}

// digestSkipDirs is the union of the directories the other repository
// scanners skip: secretscan.DefaultSkipDirs and misconfig's skipDir set.
var digestSkipDirs = func() map[string]bool {
	m := map[string]bool{".terraform": true, "vendor": true}
	for k, v := range secretscan.DefaultSkipDirs {
		m[k] = v
	}
	return m
}()

const foxguardConfigName = ".foxguard.yml"

// ComputeDigest returns "sha256:<64 hex>" over the relative path and content
// of every file Foxguard would scan, in lexical walk order, followed by the
// Foxguard version, the canonicalized .foxguard.yml and the verifier
// identity. File modification times are not hashed. Any read failure returns
// an empty string and a non-nil error.
func ComputeDigest(ctx context.Context, root string, in DigestInput) (string, error) {
	h := sha256.New()
	sep := []byte{0}
	buf := make([]byte, 32*1024)

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			if p != root && digestSkipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if in.MaxFileBytes > 0 && info.Size() > in.MaxFileBytes {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write(sep)
		if _, err := io.CopyBuffer(h, f, buf); err != nil {
			return err
		}
		h.Write(sep)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("codescan digest: %w", err)
	}

	cfg, err := canonicalFoxguardConfig(root)
	if err != nil {
		return "", fmt.Errorf("codescan digest: %w", err)
	}
	for _, part := range []string{
		"foxguard-version:" + in.FoxguardVersion,
		"foxguard-config:" + cfg,
		"verifier-model:" + in.VerifierModel,
		"verifier-prompt:" + in.VerifierPromptVersion,
	} {
		h.Write([]byte(part))
		h.Write(sep)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// canonicalFoxguardConfig finds .foxguard.yml the way Foxguard does, from
// root upward, and returns a canonical form of its content, or "" when none
// exists. A failure to read the file in root is an error; failures on
// ancestor directories are treated as "not found".
func canonicalFoxguardConfig(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	for dir := abs; ; {
		b, err := os.ReadFile(filepath.Join(dir, foxguardConfigName))
		switch {
		case err == nil:
			return canonicalYAML(b), nil
		case errors.Is(err, fs.ErrNotExist):
		case dir == abs:
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// canonicalYAML re-encodes parsed YAML (yaml.v3 emits map keys sorted), so
// formatting and key order do not change the digest. Unparseable content is
// used verbatim, so any edit still changes the digest.
func canonicalYAML(b []byte) string {
	var v any
	if err := yaml.Unmarshal(b, &v); err != nil {
		return "raw:" + string(b)
	}
	out, err := yaml.Marshal(v)
	if err != nil {
		return "raw:" + string(b)
	}
	return "yaml:" + string(out)
}
