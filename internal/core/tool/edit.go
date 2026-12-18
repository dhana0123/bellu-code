package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
)

type editTool struct{ paths *Paths }

// NewEdit returns the tool that replaces exact text in a file.
func NewEdit(p *Paths) Tool { return &editTool{paths: p} }

type editInput struct {
	Path       string `json:"path"`
	OldString  string `json:"oldString"`
	NewString  string `json:"newString"`
	ReplaceAll bool   `json:"replaceAll"`
}

func (*editTool) Name() string { return "edit" }

func (*editTool) Description() string {
	return "Edit the contents of a file by finding and replacing exact text. When editing text from Read output, preserve the exact indentation (tabs or spaces) and omit the line-number prefix, such as `1: `. Never include the prefix in oldString or newString. Write line breaks as \\n; the file's existing CRLF or LF line endings are matched and preserved. To change line endings themselves, make oldString and newString differ only in \\r; that edit applies to the exact bytes. If there is no exact match, the edit retries while ignoring typographic quote, dash, and space variants, then trailing whitespace on each line. The edit fails if oldString is not found. By default, oldString must identify a UNIQUE location. Multiple matches FAIL unless replaceAll is true. Add more surrounding context to disambiguate, or set replaceAll to true to replace every occurrence. Use replaceAll when the change should apply to every occurrence, such as renaming a variable."
}

func (*editTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"path":       fsString("File to edit"),
		"oldString":  fsString("Exact text to find and replace"),
		"newString":  fsString("Text to replace oldString with (must differ from oldString)"),
		"replaceAll": fsBool("Whether to replace every occurrence of oldString. When false, oldString must match exactly once. Defaults to false."),
	}, "path", "oldString", "newString")
}

func (t *editTool) Target(input json.RawMessage) (Target, error) {
	var in editInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	return fsPathTarget(t.paths, in.Path)
}

func (t *editTool) Run(ctx context.Context, call Call) (Result, error) {
	var in editInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	if in.OldString == in.NewString {
		return ErrorResult("No changes to apply: oldString and newString are identical."), nil
	}
	if in.OldString == "" {
		return ErrorResult("oldString must not be empty. Use write to create or overwrite a file."), nil
	}
	abs, _, err := t.paths.Resolve(in.Path)
	if err != nil {
		return ErrorResult("Unable to edit %s: %v", in.Path, err), nil
	}
	defer fsLock(abs)()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrorResult("File not found: %s", in.Path), nil
		}
		return ErrorResult("Unable to edit %s: %v", in.Path, err), nil
	}
	if info.IsDir() {
		return ErrorResult("Path is a directory, not a file: %s", in.Path), nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return ErrorResult("Unable to edit %s: %v", in.Path, err), nil
	}
	source, bom := fsSplitBOM(raw)

	// Strings that differ only in \r ask to change line endings themselves,
	// so they apply to the exact bytes. Every other edit matches the LF view
	// the read tool shows the model and keeps the file's endings.
	endingsOnly := strings.ReplaceAll(in.OldString, "\r", "") == strings.ReplaceAll(in.NewString, "\r", "")
	var matches []span
	var replace func(span) string
	if endingsOnly {
		matches = findOccurrences(source, in.OldString)
		replace = func(span) string { return in.NewString }
	} else {
		matches, replace = matchView(source, in.OldString, in.NewString)
	}

	n := len(matches)
	if n == 0 {
		msg := fmt.Sprintf("Could not find oldString in %s. It must match exactly, including whitespace and indentation.", in.Path)
		if hint := missHint(source, in.OldString, in.NewString); hint != "" {
			msg += "\n\n" + hint
		}
		return ErrorResult("%s", msg), nil
	}
	if n > 1 && !in.ReplaceAll {
		return ErrorResult("Found %d matches for oldString, but expected exactly one. Add more surrounding context to make oldString unique, or set replaceAll to true to replace every occurrence.", n), nil
	}
	apply := matches
	if !in.ReplaceAll {
		apply = matches[:1]
	}
	var b strings.Builder
	last := 0
	for _, m := range apply {
		b.WriteString(source[last:m.start])
		b.WriteString(replace(m))
		last = m.end
	}
	b.WriteString(source[last:])
	replaced := b.String()
	if replaced == source {
		if endingsOnly {
			return ErrorResult("No changes to apply: %s already has those line endings.", in.Path), nil
		}
		return ErrorResult("No changes to apply: the edit leaves %s unchanged. Line endings follow the file; to change them, write \\r explicitly in oldString or newString.", in.Path), nil
	}
	if err := os.WriteFile(abs, fsJoinBOM(replaced, bom), info.Mode().Perm()); err != nil {
		return ErrorResult("Unable to edit %s: %v", in.Path, err), nil
	}
	noun := "replacements"
	if len(apply) == 1 {
		noun = "replacement"
	}
	return Result{
		Text:     fmt.Sprintf("Edited %s (%d %s)", fsDisplay(t.paths, abs), len(apply), noun),
		Metadata: map[string]any{"replacements": len(apply)},
	}, nil
}

// span is a byte range of the source text.
type span struct{ start, end int }

func findOccurrences(content, search string) []span {
	var out []span
	for off := 0; ; {
		i := strings.Index(content[off:], search)
		if i < 0 {
			return out
		}
		out = append(out, span{off + i, off + i + len(search)})
		off += i + len(search)
	}
}

func normalizeRune(r rune) rune {
	switch {
	case strings.ContainsRune("‘’‚‛", r):
		return '\''
	case strings.ContainsRune("“”„‟", r):
		return '"'
	case strings.ContainsRune("‐‑‒–—―−", r):
		return '-'
	case r == '\u00A0' || (r >= '\u2002' && r <= '\u200A') || r == '\u202F' || r == '\u205F' || r == '\u3000':
		return ' '
	}
	return r
}

func normalizeRunes(s string) []rune {
	out := []rune(s)
	for i, r := range out {
		out[i] = normalizeRune(r)
	}
	return out
}

func normalizeString(s string) string { return string(normalizeRunes(s)) }

// findNormalized finds occurrences of search in content ignoring typographic
// quote, dash and space variants. The mapping is one rune to one rune, so
// offsets carry over to the original text.
func findNormalized(content, search string) []span {
	hay, needle := normalizeRunes(content), normalizeRunes(search)
	if len(needle) == 0 || len(needle) > len(hay) {
		return nil
	}
	byteAt := make([]int, len(hay)+1)
	i := 0
	for ri, r := range []rune(content) {
		byteAt[ri] = i
		i += utf8.RuneLen(r)
	}
	byteAt[len(hay)] = len(content)
	var out []span
	for p := 0; p+len(needle) <= len(hay); {
		if runesEqual(hay[p:p+len(needle)], needle) {
			out = append(out, span{byteAt[p], byteAt[p+len(needle)]})
			p += len(needle)
			continue
		}
		p++
	}
	return out
}

func runesEqual(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type viewLine struct {
	start, end, contentEnd int
	text                   string
	newline                bool
}

func splitViewLines(content string) []viewLine {
	var out []viewLine
	for pos := 0; pos < len(content); {
		nl := strings.IndexByte(content[pos:], '\n')
		var l viewLine
		l.start = pos
		if nl < 0 {
			l.end = len(content)
			l.text = content[pos:]
		} else {
			l.end = pos + nl + 1
			l.text = content[pos : pos+nl]
			l.newline = true
		}
		l.contentEnd = l.start + len(l.text)
		if strings.HasSuffix(l.text, "\r") {
			l.contentEnd--
		}
		out = append(out, l)
		pos = l.end
	}
	return out
}

func findLineOccurrences(content, search string) []span {
	trailing := strings.HasSuffix(search, "\n")
	expected := strings.Split(search, "\n")
	if trailing {
		expected = expected[:len(expected)-1]
	}
	key := func(s string) string { return normalizeString(strings.TrimRightFunc(s, unicode.IsSpace)) }
	for i := range expected {
		expected[i] = key(expected[i])
	}
	lines := splitViewLines(content)
	var cands []span
	for i := range lines {
		if i+len(expected) > len(lines) {
			break
		}
		ok := true
		for j, e := range expected {
			if key(lines[i+j].text) != e {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		last := lines[i+len(expected)-1]
		if trailing && !last.newline {
			continue
		}
		end := last.contentEnd
		if trailing {
			end = last.end
		}
		cands = append(cands, span{lines[i].start, end})
	}
	var out []span
	for _, c := range cands {
		if len(out) > 0 && out[len(out)-1].end > c.start {
			continue
		}
		out = append(out, c)
	}
	return out
}

func lineEnding(text, fallback string) string {
	crlf := strings.Count(text, "\r\n")
	lf := strings.Count(text, "\n") - crlf
	if crlf == lf {
		return fallback
	}
	if crlf > lf {
		return "\r\n"
	}
	return "\n"
}

// matchView matches against the LF view the read tool shows the model, then
// maps offsets back to the source, so CRLF and mixed line endings neither
// block matches nor leak into untouched regions.
func matchView(source, oldString, newString string) ([]span, func(span) string) {
	view := strings.ReplaceAll(source, "\r\n", "\n")
	var removed []int
	n := 0
	for i := 0; i+1 < len(source); i++ {
		if source[i] == '\r' && source[i+1] == '\n' {
			removed = append(removed, i-n)
			n++
		}
	}
	fileEnding := lineEnding(source, "\n")
	search := strings.ReplaceAll(oldString, "\r\n", "\n")
	replacement := strings.ReplaceAll(newString, "\r\n", "\n")

	found := findOccurrences(view, search)
	if len(found) == 0 {
		found = findNormalized(view, search)
	}
	if len(found) == 0 {
		found = findLineOccurrences(view, search)
	}
	before := func(off int) int { return sort.SearchInts(removed, off) }
	out := make([]span, len(found))
	for i, m := range found {
		out[i] = span{m.start + before(m.start), m.end + before(m.end)}
	}
	return out, func(m span) string {
		region := source[m.start:m.end]
		ending := lineEnding(region, fileEnding)
		if ending == "\r\n" {
			return strings.ReplaceAll(replacement, "\n", "\r\n")
		}
		return replacement
	}
}

const (
	hintLines      = 12
	hintLineLength = 200
)

// missHint helps the next attempt succeed without rereading the file: either
// newString is already there, or the lines closest to oldString, numbered like
// read output. Lines vote for where oldString starts when they match ignoring
// whitespace; at least half must agree.
func missHint(source, oldString, newString string) string {
	view := strings.ReplaceAll(source, "\r\n", "\n")
	replacement := strings.ReplaceAll(newString, "\r\n", "\n")
	if len(strings.TrimSpace(replacement)) >= 20 && strings.Contains(normalizeString(view), normalizeString(replacement)) {
		return "newString is already in the file, so this edit may already be applied."
	}
	key := func(s string) string { return strings.Join(strings.Fields(normalizeString(s)), " ") }
	distinct := func(s string) bool {
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				return true
			}
		}
		return false
	}
	lines := strings.Split(view, "\n")
	search := strings.Split(strings.ReplaceAll(oldString, "\r\n", "\n"), "\n")
	positions := map[string][]int{}
	for i, l := range lines {
		k := key(l)
		if distinct(k) {
			positions[k] = append(positions[k], i)
		}
	}
	votes := map[int]int{}
	wanted := 0
	for off, l := range search {
		k := key(l)
		if !distinct(k) {
			continue
		}
		wanted++
		for _, idx := range positions[k] {
			votes[idx-off]++
		}
	}
	start, count := 0, 0
	for s, c := range votes {
		if c > count || (c == count && s < start) {
			start, count = s, c
		}
	}
	if count == 0 || count*2 < wanted {
		return ""
	}
	var matched []int
	for off, l := range search {
		k := key(l)
		idx := start + off
		if k != "" && idx >= 0 && idx < len(lines) && key(lines[idx]) == k {
			matched = append(matched, idx)
		}
	}
	if len(matched) == 0 {
		return ""
	}
	from := matched[0]
	to := min(matched[len(matched)-1]+1, from+hintLines)
	out := []string{"The closest lines in the file:"}
	for i := from; i < to; i++ {
		l := lines[i]
		if len(l) > hintLineLength {
			cut := hintLineLength
			for cut > 0 && !utf8.RuneStart(l[cut]) {
				cut--
			}
			l = l[:cut] + "…"
		}
		out = append(out, fmt.Sprintf("%d: %s", i+1, l))
	}
	return strings.Join(out, "\n")
}

// WithPaths returns the tool working in the folder of p.
func (*editTool) WithPaths(p *Paths) Tool { return &editTool{paths: p} }
