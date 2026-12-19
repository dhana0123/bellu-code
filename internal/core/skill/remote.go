package skill

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxInstallFiles = 64
	maxFileBytes    = 2 << 20
	maxIndexBytes   = 10 << 20
)

// ErrInvalid marks a request the caller got wrong (maps to HTTP 400).
var ErrInvalid = errors.New("invalid skill install request")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// IndexFile is one downloadable file of a skill.
type IndexFile struct {
	Path   string `json:"path"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// IndexEntry is one skill listed in a Skill_Index.
type IndexEntry struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Version     string      `json:"version"`
	Files       []IndexFile `json:"files"`
}

// CacheDir returns the skill cache folder below home.
func CacheDir(home string) string {
	return filepath.Join(home, ".cache", "bellu", "skills")
}

func requireHTTPS(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return invalid("url must use https")
	}
	return nil
}

func get(ctx context.Context, c *http.Client, raw string, limit int64) ([]byte, error) {
	if c == nil {
		c = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, invalid("bad url")
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", raw, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: status %d", raw, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", raw, err)
	}
	if int64(len(data)) > limit {
		return nil, invalid("%s exceeds %d bytes", raw, limit)
	}
	return data, nil
}

// FetchIndex downloads a Skill_Index. The body is a JSON array of entries or
// an object with a "skills" array.
func FetchIndex(ctx context.Context, c *http.Client, rawURL string) ([]IndexEntry, error) {
	if err := requireHTTPS(rawURL); err != nil {
		return nil, err
	}
	data, err := get(ctx, c, rawURL, maxIndexBytes)
	if err != nil {
		return nil, err
	}
	var entries []IndexEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		var wrapped struct {
			Skills []IndexEntry `json:"skills"`
		}
		if err2 := json.Unmarshal(data, &wrapped); err2 != nil {
			return nil, invalid("skill index is not valid JSON")
		}
		entries = wrapped.Skills
	}
	return entries, nil
}

func safeSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\:`+"\x00") && !strings.HasPrefix(s, ".")
}

func safeRel(p string) bool {
	if p == "" || strings.ContainsRune(p, 0) || strings.Contains(p, `\`) || strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "" || seg == "." {
			return false
		}
	}
	return path.Clean(p) == p
}

// Install downloads the entry into cacheDir/<name>/<version>/ and returns that
// directory. If it already exists, Install returns without any request. On any
// failure the cache is left unchanged.
func Install(ctx context.Context, c *http.Client, cacheDir string, e IndexEntry) (string, error) {
	if !safeSegment(e.Name) || !safeSegment(e.Version) {
		return "", invalid("unsafe skill name or version")
	}
	target := filepath.Join(cacheDir, e.Name, e.Version)
	if st, err := os.Stat(target); err == nil && st.IsDir() {
		return target, nil
	}
	if len(e.Files) == 0 || len(e.Files) > maxInstallFiles {
		return "", invalid("skill must list 1 to %d files", maxInstallFiles)
	}
	seen := map[string]bool{}
	for _, f := range e.Files {
		if !safeRel(f.Path) {
			return "", invalid("unsafe file path %q", f.Path)
		}
		if seen[f.Path] {
			return "", invalid("duplicate file path %q", f.Path)
		}
		seen[f.Path] = true
		if err := requireHTTPS(f.URL); err != nil {
			return "", err
		}
	}
	parent := filepath.Dir(target)
	_, statErr := os.Stat(parent)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	createdParent := statErr != nil
	tmp, err := os.MkdirTemp(parent, ".tmp-"+e.Version+"-")
	if err != nil {
		return "", err
	}
	defer func() {
		os.RemoveAll(tmp)
		if createdParent {
			os.Remove(parent) // only succeeds when empty
		}
	}()
	for _, f := range e.Files {
		data, err := get(ctx, c, f.URL, maxFileBytes)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(f.SHA256)) {
			return "", invalid("digest mismatch for %q", f.Path)
		}
		dst := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, bytes.Clone(data), 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		if st, serr := os.Stat(target); serr == nil && st.IsDir() {
			return target, nil // lost a race with a concurrent install
		}
		return "", err
	}
	return target, nil
}
