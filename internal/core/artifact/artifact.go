// Package artifact keeps the files the agent makes for the user to look at:
// a web page, a chart, a report. Each artifact belongs to a session; every
// change writes a new version folder, so a reader never sees half a change.
package artifact

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Limits of one artifact.
const (
	MaxFiles     = 64
	MaxFileBytes = 1 << 20
	MaxBytes     = 8 << 20
	MaxPath      = 200
	MaxTitle     = 200
)

var (
	// ErrInvalid wraps every validation failure.
	ErrInvalid = errors.New("artifact: invalid")
	// ErrNotFound means the artifact or the file does not exist.
	ErrNotFound = errors.New("artifact: not found")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Manager stores artifacts: rows in the session store, files under Dir.
type Manager struct {
	Store *session.Store
	// Dir holds one folder per artifact, with one sub-folder per version.
	Dir string

	mu sync.Mutex // serialises changes, so versions never race
}

// Input creates an artifact. Files holds text, Binary holds base64-encoded
// bytes; a path may be in only one of them.
type Input struct {
	Title  string            `json:"title" jsonschema:"Short title shown to the user"`
	Entry  string            `json:"entry,omitempty" jsonschema:"The file shown first; defaults to index.html, then the first file"`
	Files  map[string]string `json:"files,omitempty" jsonschema:"Text files by path, like {\"index.html\": \"...\"}"`
	Binary map[string]string `json:"binary,omitempty" jsonschema:"Binary files by path, base64-encoded, like {\"chart.png\": \"iVBOR...\"}"`
}

// Change updates an artifact. Files and Binary are written or replaced;
// Remove deletes files. Nil fields keep their value.
type Change struct {
	Title  *string           `json:"title,omitempty"`
	Entry  *string           `json:"entry,omitempty"`
	Files  map[string]string `json:"files,omitempty" jsonschema:"Text files to write or replace, by path"`
	Binary map[string]string `json:"binary,omitempty" jsonschema:"Binary files to write or replace, base64-encoded"`
	Remove []string          `json:"remove,omitempty" jsonschema:"Paths of files to delete"`
}

// Content is one file of an artifact as it is read back.
type Content struct {
	Path        string
	ContentType string
	Bytes       []byte
	Binary      bool
}

// Text is the content as text, or base64 for a binary file.
func (c Content) Text() string {
	if c.Binary {
		return base64.StdEncoding.EncodeToString(c.Bytes)
	}
	return string(c.Bytes)
}

// merge joins text and base64 files into one byte map.
func merge(text, binary map[string]string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(text)+len(binary))
	for p, body := range text {
		if !utf8.ValidString(body) {
			return nil, invalid("file %q is not UTF-8 text; pass it base64-encoded under binary", p)
		}
		out[p] = []byte(body)
	}
	for p, enc := range binary {
		if _, dup := out[p]; dup {
			return nil, invalid("file %q is given twice", p)
		}
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
		if err != nil {
			return nil, invalid("file %q is not valid base64", p)
		}
		out[p] = b
	}
	return out, nil
}

// CleanPath checks a path inside an artifact and returns it in clean form.
func CleanPath(p string) (string, error) {
	if p == "" || len(p) > MaxPath || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") || !utf8.ValidString(p) {
		return "", invalid("bad file path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", invalid("bad file path %q", p)
		}
	}
	return p, nil
}

func (m *Manager) versionDir(id string, v int) string {
	return filepath.Join(m.Dir, id, fmt.Sprintf("v%d", v))
}

// Create validates in, writes its files and stores the artifact.
func (m *Manager) Create(ctx context.Context, sessionID string, in Input) (session.Artifact, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" || len([]rune(title)) > MaxTitle {
		return session.Artifact{}, invalid("title must be 1 to %d characters", MaxTitle)
	}
	raw, err := merge(in.Files, in.Binary)
	if err != nil {
		return session.Artifact{}, err
	}
	files, err := check(raw)
	if err != nil {
		return session.Artifact{}, err
	}
	entry, err := pickEntry(in.Entry, files)
	if err != nil {
		return session.Artifact{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := session.Artifact{ID: session.NewArtifactID(), SessionID: sessionID, Title: title, Entry: entry, Version: 1, Files: list(files)}
	dir := m.versionDir(a.ID, 1)
	if err := writeAll(dir, files); err != nil {
		return session.Artifact{}, err
	}
	out, err := m.Store.CreateArtifact(ctx, a)
	if err != nil {
		_ = os.RemoveAll(filepath.Join(m.Dir, a.ID))
		return session.Artifact{}, err
	}
	return out, nil
}

// Update applies ch as a new version.
func (m *Manager) Update(ctx context.Context, id string, ch Change) (session.Artifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, err := m.Store.GetArtifact(ctx, id)
	if err != nil {
		return session.Artifact{}, notFound(err)
	}
	files := map[string][]byte{}
	for _, f := range a.Files {
		b, err := os.ReadFile(filepath.Join(m.versionDir(id, a.Version), filepath.FromSlash(f.Path)))
		if err != nil {
			return session.Artifact{}, err
		}
		files[f.Path] = b
	}
	for _, p := range ch.Remove {
		c, err := CleanPath(p)
		if err != nil {
			return session.Artifact{}, err
		}
		if _, ok := files[c]; !ok {
			return session.Artifact{}, invalid("no file %q to remove", p)
		}
		delete(files, c)
	}
	added, err := merge(ch.Files, ch.Binary)
	if err != nil {
		return session.Artifact{}, err
	}
	for p, body := range added {
		c, err := CleanPath(p)
		if err != nil {
			return session.Artifact{}, err
		}
		files[c] = body
	}
	clean, err := check(files)
	if err != nil {
		return session.Artifact{}, err
	}
	if ch.Title != nil {
		t := strings.TrimSpace(*ch.Title)
		if t == "" || len([]rune(t)) > MaxTitle {
			return session.Artifact{}, invalid("title must be 1 to %d characters", MaxTitle)
		}
		a.Title = t
	}
	entry := a.Entry
	if ch.Entry != nil {
		entry = *ch.Entry
	}
	if _, ok := clean[entry]; !ok && ch.Entry == nil {
		entry = "" // the old entry was removed: pick again
	}
	if a.Entry, err = pickEntry(entry, clean); err != nil {
		return session.Artifact{}, err
	}
	prev := a.Version
	a.Version++
	a.Files = list(clean)
	dir := m.versionDir(id, a.Version)
	if err := writeAll(dir, clean); err != nil {
		return session.Artifact{}, err
	}
	out, err := m.Store.SaveArtifact(ctx, a, prev)
	if err != nil {
		_ = os.RemoveAll(dir)
		return session.Artifact{}, notFound(err)
	}
	_ = os.RemoveAll(m.versionDir(id, prev))
	return out, nil
}

// Read returns one file of the current version.
func (m *Manager) Read(ctx context.Context, id, p string) (Content, error) {
	a, err := m.Store.GetArtifact(ctx, id)
	if err != nil {
		return Content{}, notFound(err)
	}
	c, err := CleanPath(p)
	if err != nil {
		return Content{}, err
	}
	if !slices.ContainsFunc(a.Files, func(f session.ArtifactFile) bool { return f.Path == c }) {
		return Content{}, fmt.Errorf("%w: no file %q", ErrNotFound, p)
	}
	b, err := os.ReadFile(filepath.Join(m.versionDir(id, a.Version), filepath.FromSlash(c)))
	if err != nil {
		return Content{}, err
	}
	return Content{Path: c, ContentType: ContentType(c), Bytes: b, Binary: !utf8.Valid(b)}, nil
}

// Delete removes an artifact and its files.
func (m *Manager) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.Store.DeleteArtifact(ctx, id); err != nil {
		return notFound(err)
	}
	return os.RemoveAll(filepath.Join(m.Dir, id))
}

// Prune deletes the folders of artifacts that no longer exist (their
// session was deleted) and of old versions left by a crash.
func (m *Manager) Prune(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	all, err := m.Store.ListArtifacts(ctx, "")
	if err != nil {
		return err
	}
	live := map[string]int{}
	for _, a := range all {
		live[a.ID] = a.Version
	}
	entries, err := os.ReadDir(m.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		v, ok := live[e.Name()]
		if !ok {
			_ = os.RemoveAll(filepath.Join(m.Dir, e.Name()))
			continue
		}
		vers, _ := os.ReadDir(filepath.Join(m.Dir, e.Name()))
		for _, d := range vers {
			if d.Name() != fmt.Sprintf("v%d", v) {
				_ = os.RemoveAll(filepath.Join(m.Dir, e.Name(), d.Name()))
			}
		}
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	if errors.Is(err, session.ErrInvalid) {
		return invalid("the artifact changed at the same time; try again")
	}
	return err
}

// check validates a file set and returns it with clean paths.
func check(files map[string][]byte) (map[string][]byte, error) {
	if len(files) == 0 {
		return nil, invalid("an artifact needs at least one file")
	}
	if len(files) > MaxFiles {
		return nil, invalid("an artifact has at most %d files", MaxFiles)
	}
	out := make(map[string][]byte, len(files))
	total := 0
	for p, body := range files {
		c, err := CleanPath(p)
		if err != nil {
			return nil, err
		}
		if _, dup := out[c]; dup {
			return nil, invalid("file %q is given twice", p)
		}
		if len(body) > MaxFileBytes {
			return nil, invalid("file %q is larger than %d bytes", p, MaxFileBytes)
		}
		total += len(body)
		out[c] = body
	}
	// A file may not also be a folder of another file.
	for p := range out {
		for q := range out {
			if strings.HasPrefix(q, p+"/") {
				return nil, invalid("%q is both a file and a folder", p)
			}
		}
	}
	if total > MaxBytes {
		return nil, invalid("an artifact holds at most %d bytes", MaxBytes)
	}
	return out, nil
}

func pickEntry(entry string, files map[string][]byte) (string, error) {
	if entry != "" {
		c, err := CleanPath(entry)
		if err != nil {
			return "", err
		}
		if _, ok := files[c]; !ok {
			return "", invalid("entry %q is not one of the files", entry)
		}
		return c, nil
	}
	if _, ok := files["index.html"]; ok {
		return "index.html", nil
	}
	l := list(files)
	return l[0].Path, nil
}

func list(files map[string][]byte) []session.ArtifactFile {
	out := make([]session.ArtifactFile, 0, len(files))
	for p, body := range files {
		out = append(out, session.ArtifactFile{Path: p, Size: len(body), Binary: !utf8.Valid(body)})
	}
	slices.SortFunc(out, func(a, b session.ArtifactFile) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// writeAll writes files into a fresh dir through a temporary folder.
func writeAll(dir string, files map[string][]byte) error {
	tmp := dir + ".tmp"
	_ = os.RemoveAll(tmp)
	for p, body := range files {
		full := filepath.Join(tmp, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(full, body, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	_ = os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

// refAttr finds src and href attributes and CSS url() references.
var refAttr = regexp.MustCompile(`(?i)(\b(?:src|href)\s*=\s*)("([^"]*)"|'([^']*)')|(url\(\s*)(["']?)([^"')]+)(["']?\s*\))`)

// ContentType is the media type of an artifact file.
func ContentType(p string) string {
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "text/plain; charset=utf-8"
}

// Preview is what the artifact panel shows.
type Preview struct {
	Entry       string
	ContentType string
	// Content is the entry as text; for a binary entry (an image) it is
	// base64 and Binary is set.
	Content string
	Binary  bool
}

// Preview returns the entry file of an artifact. In an HTML entry every
// relative reference to another file of the artifact is replaced by a data:
// URL, so the page renders in a sandboxed frame without any request back to
// the server. Other entries are returned as they are.
func (m *Manager) Preview(ctx context.Context, id string) (Preview, error) {
	a, err := m.Store.GetArtifact(ctx, id)
	if err != nil {
		return Preview{}, notFound(err)
	}
	read := func(p string) ([]byte, bool) {
		if !slices.ContainsFunc(a.Files, func(f session.ArtifactFile) bool { return f.Path == p }) {
			return nil, false
		}
		b, err := os.ReadFile(filepath.Join(m.versionDir(id, a.Version), filepath.FromSlash(p)))
		return b, err == nil
	}
	main, ok := read(a.Entry)
	if !ok {
		return Preview{}, fmt.Errorf("%w: entry %q", ErrNotFound, a.Entry)
	}
	out := Preview{Entry: a.Entry, ContentType: ContentType(a.Entry)}
	if !utf8.Valid(main) {
		out.Content, out.Binary = base64.StdEncoding.EncodeToString(main), true
		return out, nil
	}
	ext := strings.ToLower(path.Ext(a.Entry))
	if ext != ".html" && ext != ".htm" {
		out.Content = string(main)
		return out, nil
	}
	out.Content = inline(string(main), path.Dir(a.Entry), read, 0)
	return out, nil
}

// inline replaces references in text (a file in folder dir) by data: URLs.
// CSS files are inlined recursively, two levels deep.
func inline(text, dir string, read func(string) ([]byte, bool), depth int) string {
	return refAttr.ReplaceAllStringFunc(text, func(m string) string {
		g := refAttr.FindStringSubmatch(m)
		ref, pre, post := g[3]+g[4], g[1], ""
		if g[5] != "" {
			ref, pre, post = g[7], g[5]+g[6], g[8]
		}
		if ref == "" || strings.Contains(ref, ":") || strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "//") {
			return m // absolute, external or fragment: left alone
		}
		clean := strings.SplitN(strings.SplitN(ref, "#", 2)[0], "?", 2)[0]
		target := path.Clean(path.Join(dir, clean))
		body, ok := read(target)
		if !ok {
			return m
		}
		if strings.EqualFold(path.Ext(target), ".css") && depth < 2 && utf8.Valid(body) {
			body = []byte(inline(string(body), path.Dir(target), read, depth+1))
		}
		url := "data:" + ContentType(target) + ";base64," + base64.StdEncoding.EncodeToString(body)
		if g[5] != "" {
			return pre + url + post
		}
		return pre + `"` + url + `"`
	})
}
