package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const (
	cacheBodyFile = "catalog.json"
	cacheMetaFile = "catalog.meta.json"
)

// diskCache is the Catalog_Cache: the models.dev document plus its validators,
// under dir (the Bellu data dir's catalog folder). A zero dir is disabled.
type diskCache struct{ dir string }

// cached is one stored document. URL is the source it came from, so a changed
// endpoints.catalog never serves another source's cache.
type cached struct {
	URL    string
	Body   []byte
	ETag   string
	Digest string // sha256 hex of Body
	Saved  time.Time
}

type cacheMeta struct {
	URL    string    `json:"url"`
	ETag   string    `json:"etag,omitempty"`
	Digest string    `json:"digest"`
	Saved  time.Time `json:"saved"`
}

func digestOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Load returns the cache for url. It reports false when the cache is missing,
// unreadable, for another url, or fails its digest check.
func (d diskCache) Load(url string) (cached, bool) {
	if d.dir == "" {
		return cached{}, false
	}
	mb, err := os.ReadFile(filepath.Join(d.dir, cacheMetaFile))
	if err != nil {
		return cached{}, false
	}
	var m cacheMeta
	if json.Unmarshal(mb, &m) != nil || m.URL != url || m.Digest == "" {
		return cached{}, false
	}
	body, err := os.ReadFile(filepath.Join(d.dir, cacheBodyFile))
	if err != nil || digestOf(body) != m.Digest {
		return cached{}, false
	}
	return cached{URL: m.URL, Body: body, ETag: m.ETag, Digest: m.Digest, Saved: m.Saved}, true
}

// Store writes the body, then the metadata, each through a temp file and a
// rename. The metadata carries the body digest, so a body without matching
// metadata is never read.
func (d diskCache) Store(c cached) error {
	if d.dir == "" {
		return nil
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return err
	}
	c.Digest = digestOf(c.Body)
	if c.Saved.IsZero() {
		c.Saved = time.Now().UTC()
	}
	if err := writeAtomic(filepath.Join(d.dir, cacheBodyFile), c.Body); err != nil {
		return err
	}
	return d.writeMeta(cacheMeta{URL: c.URL, ETag: c.ETag, Digest: c.Digest, Saved: c.Saved})
}

// Touch updates only the Saved time (after a 304).
func (d diskCache) Touch(url string) error {
	if d.dir == "" {
		return nil
	}
	c, ok := d.Load(url)
	if !ok {
		return nil
	}
	return d.writeMeta(cacheMeta{URL: c.URL, ETag: c.ETag, Digest: c.Digest, Saved: time.Now().UTC()})
}

func (d diskCache) writeMeta(m cacheMeta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(d.dir, cacheMetaFile), b)
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
