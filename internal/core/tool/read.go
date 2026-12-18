package tool

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	maxReadLines      = 2000
	maxReadBytes      = 50 * 1024
	maxMediaBytes     = 20 * 1024 * 1024
	binarySniffBytes  = 256 * 1024
	tailLines         = 100
	lineTruncatedNote = "... (line truncated to 2000 chars)"
)

type readTool struct{ paths *Paths }

// NewRead returns the read tool for files and directories.
func NewRead(p *Paths) Tool { return &readTool{paths: p} }

type readInput struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset"`
	Limit  *int   `json:"limit"`
}

func (*readTool) Name() string { return "read" }

func (*readTool) Description() string {
	return "Read the contents of a file or directory. Supports text files, images, and PDFs. Each text line is prefixed by its 1-based line number as <line>: <content>. The prefix is for reference and is not part of the file content. Directory entries are returned one per line. Use offset and limit to read large files or directories in sections. Prefer one larger read over many small slices, and use grep to find specific content in large files."
}

func (*readTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"path":   fsString("File or directory to read"),
		"offset": fsInt("The line or directory entry to start reading from (1-based)"),
		"limit":  fsInt("The maximum number of lines or directory entries to read (defaults to and capped at 2000)"),
	}, "path")
}

func (t *readTool) Target(input json.RawMessage) (Target, error) {
	var in readInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	tg, err := fsPathTarget(t.paths, in.Path)
	if err == nil && tg.Outside && t.paths.Readable(tg.Value) {
		tg.Outside = false
	}
	return tg, err
}

func (t *readTool) Run(ctx context.Context, call Call) (Result, error) {
	var in readInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	abs, _, err := t.paths.Resolve(in.Path)
	if err != nil {
		return ErrorResult("Unable to read %s: %v", in.Path, err), nil
	}
	offset, limit := 0, 0
	if in.Offset != nil {
		offset = *in.Offset
	}
	if in.Limit != nil {
		limit = *in.Limit
	}
	if limit < 0 {
		return ErrorResult("limit must not be negative"), nil
	}

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrorResult("%s", t.missing(in.Path, abs)), nil
		}
		return ErrorResult("Unable to read %s: %v", in.Path, err), nil
	}
	if info.IsDir() {
		return t.readDir(in.Path, abs, offset, limit)
	}
	if !info.Mode().IsRegular() {
		return ErrorResult("Path is not a file or directory: %s", in.Path), nil
	}
	return t.readFile(in.Path, abs, info.Size(), offset, limit)
}

func (t *readTool) readDir(display, abs string, offset, limit int) (Result, error) {
	if offset < 0 {
		return ErrorResult("A negative offset only works for files, and %s is a directory", display), nil
	}
	items, err := os.ReadDir(abs)
	if err != nil {
		return ErrorResult("Unable to read %s: %v", display, err), nil
	}
	type entry struct {
		name  string
		isDir bool
	}
	var all []entry
	for _, it := range items {
		typ := it.Type()
		isDir := it.IsDir()
		if typ&fs.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(abs, it.Name())); err == nil && st.IsDir() {
				isDir = true
			}
		} else if !isDir && !typ.IsRegular() {
			continue
		}
		name := it.Name()
		if isDir {
			name += string(filepath.Separator)
		}
		all = append(all, entry{name: name, isDir: isDir})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].isDir != all[j].isDir {
			return all[i].isDir
		}
		return all[i].name < all[j].name
	})
	if offset == 0 {
		offset = 1
	}
	if limit == 0 || limit > maxReadLines {
		limit = maxReadLines
	}
	start := offset - 1
	if start > len(all) {
		start = len(all)
	}
	end := start + limit
	if end > len(all) {
		end = len(all)
	}
	sel := all[start:end]
	lines := make([]string, 0, len(sel)+2)
	if len(sel) == 0 {
		lines = append(lines, fmt.Sprintf("Read directory %s, 0 entries", display))
	} else {
		lines = append(lines, fmt.Sprintf("Read directory %s, entries %d-%d", display, start+1, start+len(sel)))
	}
	for _, e := range sel {
		lines = append(lines, e.name)
	}
	truncated := end < len(all)
	if truncated {
		lines = append(lines, fmt.Sprintf("[Output truncated. Continue reading with offset: %d]", end+1))
	}
	return Result{Text: strings.Join(lines, "\n"), Metadata: map[string]any{"truncated": truncated}}, nil
}

func (t *readTool) readFile(display, abs string, size int64, offset, limit int) (Result, error) {
	data, err := os.ReadFile(abs)
	if err != nil {
		return ErrorResult("Unable to read %s: %v", display, err), nil
	}
	sniff := data
	if len(sniff) > binarySniffBytes {
		sniff = sniff[:binarySniffBytes]
	}
	if mime := fsMediaMime(sniff); mime != "" {
		if size > maxMediaBytes {
			return ErrorResult("Media exceeds %d byte ingestion limit: %s", maxMediaBytes, display), nil
		}
		label := "Image read successfully"
		if mime == "application/pdf" {
			label = "PDF read successfully"
		}
		return Result{Text: label, Metadata: map[string]any{
			"mime":   mime,
			"base64": base64.StdEncoding.EncodeToString(data),
			"name":   filepath.Base(abs),
		}}, nil
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		return ErrorResult("Cannot read binary file: %s", display), nil
	}

	text, _ := fsSplitBOM(data)
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	total := len(lines)

	pageLimit := limit
	if pageLimit == 0 || pageLimit > maxReadLines {
		pageLimit = maxReadLines
	}
	start := offset // 1-based
	pastEnd := false
	switch {
	case offset < 0:
		start = total + offset + 1
		if start < 1 {
			start = 1
		}
	case offset == 0:
		start = 1
	case offset > max(total, 1):
		// Past the end: return the file's last lines.
		pastEnd = true
		n := tailLines
		if limit > 0 && limit < n {
			n = limit
		}
		start = total - n + 1
		if start < 1 {
			start = 1
		}
		pageLimit = total - start + 1
	}

	var out []string
	bytesUsed := 0
	next := 0
	for i := start - 1; i < total; i++ {
		if len(out) >= pageLimit {
			next = i + 1
			break
		}
		l := fsClampLine(lines[i])
		sz := len(l)
		if len(out) > 0 {
			sz++
		}
		if bytesUsed+sz > maxReadBytes {
			next = i + 1
			break
		}
		out = append(out, l)
		bytesUsed += sz
	}

	var b strings.Builder
	if len(out) == 0 {
		fmt.Fprintf(&b, "Read file %s, 0 lines", display)
	} else {
		fmt.Fprintf(&b, "Read file %s, lines %d-%d", display, start, start+len(out)-1)
	}
	if pastEnd {
		noun := "lines"
		if total == 1 {
			noun = "line"
		}
		fmt.Fprintf(&b, " (offset %d is past the end; the file has %d %s)", offset, total, noun)
	}
	for i, l := range out {
		fmt.Fprintf(&b, "\n%d: %s", start+i, l)
	}
	if next > 0 {
		fmt.Fprintf(&b, "\n[Output truncated. Continue reading with offset: %d]", next)
	}
	return Result{Text: b.String(), Metadata: map[string]any{"truncated": next > 0}}, nil
}

func fsClampLine(l string) string {
	if len(l) <= maxLineChars {
		return l
	}
	cut := maxLineChars
	for cut > 0 && !utf8.RuneStart(l[cut]) {
		cut--
	}
	return l[:cut] + lineTruncatedNote
}

func fsMediaMime(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	switch m := http.DetectContentType(b); m {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		return m
	}
	return ""
}

// missing builds the "File not found" text with similar-name suggestions.
func (t *readTool) missing(input, abs string) string {
	msg := "File not found: " + input
	dir := filepath.Dir(abs)
	if _, err := os.Stat(dir); err != nil {
		child, parent := dir, filepath.Dir(dir)
		for parent != child {
			if names, err := fsDirNames(parent); err == nil {
				msg += fmt.Sprintf("\n\nThe folder %s does not exist. The nearest folder that does is %s.", child, parent)
				if s := fsSimilarNames(names, filepath.Base(child)); len(s) > 0 {
					for i := range s {
						s[i] = filepath.Join(parent, s[i])
					}
					msg += "\n\nDid you mean one of these?\n" + strings.Join(s, "\n")
				}
				return msg
			}
			child, parent = parent, filepath.Dir(parent)
		}
		return msg
	}
	names, err := fsDirNames(dir)
	if err != nil {
		return msg
	}
	if s := fsSimilarNames(names, filepath.Base(abs)); len(s) > 0 {
		for i := range s {
			s[i] = filepath.Join(filepath.Dir(input), s[i])
		}
		msg += "\n\nDid you mean one of these?\n" + strings.Join(s, "\n")
	}
	return msg
}

func fsDirNames(dir string) ([]string, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name()
	}
	return names, nil
}

// similarNames ranks names against a missing one: same name ignoring case,
// same stem with another extension, one containing the other, then a small
// typo in the stem. At most three are returned.
func fsSimilarNames(names []string, requested string) []string {
	want := strings.ToLower(requested)
	wantStem := fsStem(want)
	typos := 2
	switch {
	case len(wantStem) < 3:
		typos = 0
	case len(wantStem) < 5:
		typos = 1
	}
	type match struct {
		name       string
		rank, dist int
	}
	var found []match
	for _, n := range names {
		if n == requested {
			continue
		}
		c := strings.ToLower(n)
		rank := 0
		switch {
		case c == want:
			rank = 1
		case fsStem(c) == wantStem:
			rank = 2
		case min(len(fsStem(c)), len(wantStem)) >= 3 &&
			(strings.Contains(c, want) || strings.Contains(want, c) || strings.Contains(fsStem(c), wantStem) || strings.Contains(wantStem, fsStem(c))):
			rank = 3
		case typos > 0 && fsAbs(len(fsStem(c))-len(wantStem)) <= typos && fsEditDistance(fsStem(c), wantStem) <= typos:
			rank = 4
		}
		if rank > 0 {
			found = append(found, match{n, rank, fsEditDistance(c, want)})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.dist != b.dist {
			return a.dist < b.dist
		}
		return a.name < b.name
	})
	var out []string
	for i := 0; i < len(found) && i < 3; i++ {
		out = append(out, found[i].name)
	}
	return out
}

func fsStem(name string) string {
	s := strings.TrimSuffix(name, filepath.Ext(name))
	if s == "" {
		return name
	}
	return s
}

func fsAbs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func fsEditDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur := make([]int, len(br)+1)
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min(min(prev[j]+1, cur[j-1]+1), prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(br)]
}

// WithPaths returns the tool working in the folder of p.
func (*readTool) WithPaths(p *Paths) Tool { return &readTool{paths: p} }
