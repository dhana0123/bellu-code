package codegraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// cacheFormat is the layout version of a cache entry file.
const cacheFormat = 1

// Cache is the Code_Graph_Cache of one repository: it maps the SHA256 of a
// source file to that file's extraction result (Requirement 14.10). The zero
// value is not usable; create one with NewCache.
//
// An entry holds no repository id and no path that callers rely on, so it is
// valid for any file with the same content. Get restores the caller's path.
type Cache struct {
	dir string
}

type cacheEntry struct {
	Format    int        `json:"format"`
	Extractor string     `json:"extractor"`
	Grammar   string     `json:"grammar"`
	Result    FileResult `json:"result"`
}

// NewCache returns the cache stored at <dataDir>/code-graph/<repoID>/_cache.
// It does not touch the disk; Put creates the directory on first write.
func NewCache(dataDir, repoID string) *Cache {
	return &Cache{dir: filepath.Join(dataDir, "code-graph", repoID, "_cache")}
}

// Dir returns the cache directory.
func (c *Cache) Dir() string { return c.dir }

func validSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// validLang reports whether l is a safe identifier for use in a file name.
func validLang(l Lang) bool {
	s := string(l)
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// file returns the entry path <sha256>.<lang>.json, so one content hash can
// hold an entry per language without the entries overwriting each other.
func (c *Cache) file(sha string, lang Lang) string {
	return filepath.Join(c.dir, sha+"."+string(lang)+".json")
}

// Get returns the cached result for the file content with the given lowercase
// hex SHA256, relabelled with path. Any problem is a miss: no entry, an
// unreadable or corrupt entry, or a format, extractor or grammar version that
// differs from the current one.
func (c *Cache) Get(sha string, lang Lang, path string) (FileResult, bool) {
	if c == nil || !validSHA(sha) || !validLang(lang) {
		return FileResult{}, false
	}
	data, err := os.ReadFile(c.file(sha, lang))
	if err != nil {
		return FileResult{}, false
	}
	var e cacheEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return FileResult{}, false
	}
	if e.Format != cacheFormat || e.Extractor != ExtractorVersion || e.Grammar != GrammarVersion(lang) || e.Result.Lang != lang {
		return FileResult{}, false
	}
	e.Result.Path = path
	return e.Result, true
}

// Put stores res under the file content SHA256. The entry is written to a
// temporary file in the cache directory and renamed, so readers never see a
// partial entry. A failure leaves any previous entry intact.
func (c *Cache) Put(sha string, lang Lang, res FileResult) error {
	if c == nil {
		return errors.New("codegraph: nil cache")
	}
	if !validSHA(sha) {
		return fmt.Errorf("codegraph: invalid cache key %q", sha)
	}
	if !validLang(lang) {
		return fmt.Errorf("codegraph: invalid cache language %q", string(lang))
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	res.Lang = lang
	data, err := json.Marshal(cacheEntry{
		Format: cacheFormat, Extractor: ExtractorVersion, Grammar: GrammarVersion(lang), Result: res,
	})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, c.file(sha, lang)); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
