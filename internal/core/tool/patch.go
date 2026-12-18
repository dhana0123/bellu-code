package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

type patchTool struct{ paths *Paths }

// NewPatch returns the tool that applies add, update, delete and move
// operations written in the model-facing patch format.
func NewPatch(p *Paths) Tool { return &patchTool{paths: p} }

type patchInput struct {
	PatchText string `json:"patchText"`
}

func (*patchTool) Name() string { return "patch" }

func (*patchTool) Description() string { return patchDescription }

const patchDescription = "Use the `patch` tool to edit files. Your patch language is a stripped-down, file-oriented diff format designed to be easy to parse and safe to apply. You can think of it as a high-level envelope:\n\n" +
	"*** Begin Patch\n[ one or more file sections ]\n*** End Patch\n\n" +
	"Within that envelope, you get a sequence of file operations.\n" +
	"You MUST include a header to specify the action you are taking.\n" +
	"Each operation starts with one of three headers:\n\n" +
	"*** Add File: <path> - create a new file. Every following line is a + line (the initial contents).\n" +
	"*** Delete File: <path> - remove an existing file. Nothing follows.\n" +
	"*** Update File: <path> - patch an existing file in place (optionally with a rename).\n\n" +
	"Example patch:\n\n```\n*** Begin Patch\n*** Add File: hello.txt\n+Hello world\n*** Update File: src/app.py\n*** Move to: src/main.py\n@@ def greet():\n-print(\"Hi\")\n+print(\"Hello, world!\")\n*** Delete File: obsolete.txt\n*** End Patch\n```\n\n" +
	"It is important to remember:\n\n" +
	"- You must include a header with your intended action (Add/Delete/Update)\n" +
	"- You must prefix new lines with `+` even when creating a new file"

func (*patchTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"patchText": fsString("The full patch text describing add, update, and delete operations"),
	}, "patchText")
}

// Target reports the files the patch touches. A single Target cannot carry
// them all: when any path (including a move destination) is outside the
// project, the target is the first such path with Outside set, so the
// permission manager asks before the patch runs. Otherwise it is the first
// path. An unparseable patch has no target; Run reports the parse error.
func (t *patchTool) Target(input json.RawMessage) (Target, error) {
	var in patchInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	hunks, err := parsePatch(in.PatchText)
	if err != nil || len(hunks) == 0 {
		return Target{}, nil
	}
	var first *Target
	for _, h := range hunks {
		paths := []string{h.path}
		if h.movePath != "" {
			paths = append(paths, h.movePath)
		}
		for _, p := range paths {
			tg, err := fsPathTarget(t.paths, p)
			if err != nil {
				return Target{}, err
			}
			if tg.Outside {
				return tg, nil
			}
			if first == nil {
				c := tg
				first = &c
			}
		}
	}
	return *first, nil
}

type patchChunk struct {
	oldLines, newLines []string
	changeContext      string
	endOfFile          bool
}

type patchHunk struct {
	kind     string // add, delete, update
	path     string
	movePath string
	contents string
	chunks   []*patchChunk
}

type patchParseError struct {
	line, reason string
	lineNumber   int
	boundary     string
}

func (e *patchParseError) Error() string {
	if e.boundary != "" {
		want := "*** End Patch"
		if e.boundary == "first" {
			want = "*** Begin Patch"
		}
		return fmt.Sprintf("The %s line of the patch must be '%s'", e.boundary, want)
	}
	if e.reason != "" {
		return fmt.Sprintf("Invalid hunk at line %d: %s", e.lineNumber, e.reason)
	}
	return fmt.Sprintf("Invalid hunk at line %d: '%s' is not a valid hunk header. Valid hunk headers: '*** Add File: {path}', '*** Delete File: {path}', '*** Update File: {path}'", e.lineNumber, e.line)
}

var heredocRe = regexp.MustCompile(`(?s)^(?:cat\s+)?<<['"]?(\w+)['"]?\s*\n(.*?)\n(\w+)\s*$`)

func stripHeredoc(s string) string {
	if m := heredocRe.FindStringSubmatch(s); m != nil && m[1] == m[3] {
		return m[2]
	}
	return s
}

func isPatchBoundary(line string) bool {
	return line == "*** End Patch" || strings.HasPrefix(line, "*** Add File: ") ||
		strings.HasPrefix(line, "*** Delete File: ") || strings.HasPrefix(line, "*** Update File: ")
}

func parsePatch(text string) ([]patchHunk, error) {
	lines := strings.Split(stripHeredoc(strings.TrimSpace(text)), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	if strings.TrimSpace(lines[0]) != "*** Begin Patch" {
		return nil, &patchParseError{boundary: "first"}
	}
	end := len(lines) - 1
	if strings.TrimSpace(lines[end]) != "*** End Patch" || end <= 0 {
		return nil, &patchParseError{boundary: "last"}
	}
	var hunks []patchHunk
	for i := 1; i < end; {
		header := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(header, "*** Add File: "):
			path := strings.TrimSpace(strings.TrimPrefix(header, "*** Add File: "))
			var content []string
			j := i + 1
			for ; j < end && !isPatchBoundary(strings.TrimSpace(lines[j])); j++ {
				if !strings.HasPrefix(lines[j], "+") {
					l := strings.TrimSpace(lines[j])
					return nil, &patchParseError{line: l, lineNumber: j + 1,
						reason: fmt.Sprintf("Invalid Add File line for '%s': expected a line starting with '+', got '%s'", path, l)}
				}
				content = append(content, lines[j][1:])
			}
			hunks = append(hunks, patchHunk{kind: "add", path: path, contents: strings.Join(content, "\n")})
			i = j
		case strings.HasPrefix(header, "*** Delete File: "):
			path := strings.TrimSpace(strings.TrimPrefix(header, "*** Delete File: "))
			if i+1 < end {
				next := strings.TrimSpace(lines[i+1])
				if !isPatchBoundary(next) {
					if strings.HasPrefix(next, "*** ") {
						return nil, &patchParseError{line: next, lineNumber: i + 2}
					}
					return nil, &patchParseError{line: next, lineNumber: i + 2,
						reason: fmt.Sprintf("Unexpected line after Delete File '%s': '%s'. Delete hunks do not contain body lines", path, next)}
				}
			}
			hunks = append(hunks, patchHunk{kind: "delete", path: path})
			i++
		case strings.HasPrefix(header, "*** Update File: "):
			path := strings.TrimSpace(strings.TrimPrefix(header, "*** Update File: "))
			next := i + 1
			for next < len(lines) && strings.TrimRight(lines[next], " \t") == "*** End of File" {
				next++
			}
			var move string
			if next < len(lines) {
				m := strings.TrimRight(lines[next], " \t")
				if m == "*** Move to:" || strings.HasPrefix(m, "*** Move to: ") {
					move = strings.TrimSpace(strings.TrimPrefix(m, "*** Move to:"))
					if move == "" {
						return nil, &patchParseError{line: strings.TrimSpace(lines[next]), lineNumber: next + 1,
							reason: fmt.Sprintf("Move destination for '%s' must not be empty", path)}
					}
					next++
				}
			}
			chunks, after, err := parseUpdateChunks(lines, next, end, path, i)
			if err != nil {
				return nil, err
			}
			hunks = append(hunks, patchHunk{kind: "update", path: path, movePath: move, chunks: chunks})
			i = after
		default:
			return nil, &patchParseError{line: header, lineNumber: i + 1}
		}
	}
	return hunks, nil
}

const unexpectedUpdateLine = "Unexpected line found in update hunk: '%s'. Every line should start with ' ' (context line), '+' (added line), or '-' (removed line)"

func parseUpdateChunks(lines []string, start, end int, path string, hunk int) ([]*patchChunk, int, error) {
	var chunks []*patchChunk
	index := start
	afterEOF := false
	for index < end {
		line := lines[index]
		upd := strings.TrimRight(line, " \t")
		if afterEOF {
			if upd == "" {
				index++
				continue
			}
			if upd == "@@" || strings.HasPrefix(upd, "@@ ") {
				afterEOF = false
			} else if isPatchBoundary(upd) {
				break
			} else {
				return nil, 0, &patchParseError{line: line, lineNumber: index + 1,
					reason: fmt.Sprintf("Expected update hunk to start with a @@ context marker, got: '%s'", line)}
			}
		}
		if upd == "*** End of File" {
			if n := len(chunks); n > 0 {
				c := chunks[n-1]
				if len(c.oldLines) == 0 && len(c.newLines) == 0 {
					return nil, 0, &patchParseError{line: upd, lineNumber: index + 1, reason: "Update hunk does not contain any lines"}
				}
				c.endOfFile = true
				afterEOF = true
			}
			index++
			continue
		}
		if isPatchBoundary(upd) {
			break
		}
		if upd == "@@" || strings.HasPrefix(upd, "@@ ") {
			if n := len(chunks); n > 0 && len(chunks[n-1].oldLines) == 0 && len(chunks[n-1].newLines) == 0 {
				return nil, 0, &patchParseError{line: line, lineNumber: index + 1, reason: fmt.Sprintf(unexpectedUpdateLine, line)}
			}
			c := &patchChunk{}
			if upd != "@@" {
				c.changeContext = strings.TrimPrefix(upd, "@@ ")
			}
			chunks = append(chunks, c)
			index++
			continue
		}
		if len(chunks) == 0 {
			chunks = append(chunks, &patchChunk{})
		}
		c := chunks[len(chunks)-1]
		switch {
		case line == "":
			c.oldLines = append(c.oldLines, "")
			c.newLines = append(c.newLines, "")
		case strings.HasPrefix(line, " "):
			c.oldLines = append(c.oldLines, line[1:])
			c.newLines = append(c.newLines, line[1:])
		case strings.HasPrefix(line, "-"):
			c.oldLines = append(c.oldLines, line[1:])
		case strings.HasPrefix(line, "+"):
			c.newLines = append(c.newLines, line[1:])
		default:
			reason := fmt.Sprintf(unexpectedUpdateLine, line)
			if len(c.oldLines) > 0 || len(c.newLines) > 0 {
				reason = fmt.Sprintf("Expected update hunk to start with a @@ context marker, got: '%s'", line)
			}
			return nil, 0, &patchParseError{line: line, lineNumber: index + 1, reason: reason}
		}
		index++
	}
	if len(chunks) == 0 {
		return nil, 0, &patchParseError{line: strings.TrimSpace(lines[hunk]), lineNumber: hunk + 1,
			reason: fmt.Sprintf("Update file hunk for path '%s' is empty", path)}
	}
	last := chunks[len(chunks)-1]
	if len(last.oldLines) == 0 && len(last.newLines) == 0 {
		l := strings.TrimSpace(lines[index])
		reason := fmt.Sprintf(unexpectedUpdateLine, l)
		if l == "*** End Patch" {
			reason = "Update hunk does not contain any lines"
		}
		return nil, 0, &patchParseError{line: l, lineNumber: index + 1, reason: reason}
	}
	return chunks, index, nil
}

type lineCompare func(a, b string) bool

var patchCompares = []lineCompare{
	func(a, b string) bool { return a == b },
	func(a, b string) bool { return strings.TrimRight(a, " \t\r\n") == strings.TrimRight(b, " \t\r\n") },
	func(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) },
	func(a, b string) bool {
		return normalizeString(strings.TrimSpace(a)) == normalizeString(strings.TrimSpace(b))
	},
}

func seekLines(lines, pattern []string, start int, eof bool) int {
	if len(pattern) == 0 {
		return -1
	}
	at := func(off int, cmp lineCompare) bool {
		for i, p := range pattern {
			if !cmp(lines[off+i], p) {
				return false
			}
		}
		return true
	}
	if eof {
		off := len(lines) - len(pattern)
		if off < start {
			return -1
		}
		for _, cmp := range patchCompares {
			if at(off, cmp) {
				return off
			}
		}
		return -1
	}
	for _, cmp := range patchCompares {
		for off := start; off <= len(lines)-len(pattern); off++ {
			if at(off, cmp) {
				return off
			}
		}
	}
	return -1
}

type replacement struct {
	start, remove int
	insert        []string
}

func computeReplacements(lines []string, path string, chunks []*patchChunk) ([]replacement, error) {
	var reps []replacement
	lineIndex := 0
	for _, c := range chunks {
		if c.changeContext != "" {
			ctx := seekLines(lines, []string{c.changeContext}, lineIndex, false)
			if ctx < 0 {
				return nil, fmt.Errorf("Failed to find context '%s' in %s", c.changeContext, path)
			}
			lineIndex = ctx + 1
		}
		if len(c.oldLines) == 0 {
			reps = append(reps, replacement{len(lines), 0, c.newLines})
			continue
		}
		oldLines, newLines := c.oldLines, c.newLines
		found := seekLines(lines, oldLines, lineIndex, c.endOfFile)
		if found < 0 && oldLines[len(oldLines)-1] == "" {
			oldLines = oldLines[:len(oldLines)-1]
			if len(newLines) > 0 && newLines[len(newLines)-1] == "" {
				newLines = newLines[:len(newLines)-1]
			}
			found = seekLines(lines, oldLines, lineIndex, c.endOfFile)
		}
		if found < 0 {
			allBlank := true
			for _, l := range c.oldLines {
				if l != "" {
					allBlank = false
				}
			}
			if allBlank {
				what := fmt.Sprintf("%d consecutive blank lines", len(c.oldLines))
				if len(c.oldLines) == 1 {
					what = "an expected blank line"
				}
				return nil, fmt.Errorf("Failed to find %s in %s", what, path)
			}
			return nil, fmt.Errorf("Failed to find expected lines in %s:\n%s", path, strings.Join(c.oldLines, "\n"))
		}
		reps = append(reps, replacement{found, len(oldLines), newLines})
		lineIndex = found + len(oldLines)
	}
	sort.SliceStable(reps, func(i, j int) bool { return reps[i].start < reps[j].start })
	return reps, nil
}

// deriveUpdate applies chunks to the original text (BOM already removed).
func deriveUpdate(path string, chunks []*patchChunk, original string) (string, error) {
	lines := strings.Split(original, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	reps, err := computeReplacements(lines, path, chunks)
	if err != nil {
		return "", err
	}
	for i := len(reps) - 1; i >= 0; i-- {
		r := reps[i]
		tail := append([]string{}, lines[r.start+r.remove:]...)
		lines = append(append(lines[:r.start], r.insert...), tail...)
	}
	if len(lines) == 0 || lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n"), nil
}

type preparedChange struct {
	kind     string
	src      string // absolute source path
	dst      string // absolute destination (add: the file; update: move target or src)
	srcLabel string
	dstLabel string
	content  []byte
}

func (t *patchTool) Run(ctx context.Context, call Call) (Result, error) {
	var in patchInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	if in.PatchText == "" {
		return ErrorResult("patchText is required"), nil
	}
	hunks, err := parsePatch(in.PatchText)
	if err != nil {
		return ErrorResult("patch verification failed: %v", err), nil
	}
	if len(hunks) == 0 {
		return ErrorResult("patch rejected: empty patch"), nil
	}

	// Resolve every path and take the locks before reading anything.
	type resolved struct{ src, dst string }
	res := make([]resolved, len(hunks))
	var lockPaths []string
	for i, h := range hunks {
		src, _, err := t.paths.Resolve(h.path)
		if err != nil {
			return ErrorResult("Unable to prepare patch at %s: %v", h.path, err), nil
		}
		res[i] = resolved{src: src, dst: src}
		lockPaths = append(lockPaths, src)
		if h.kind == "update" && h.movePath != "" {
			dst, _, err := t.paths.Resolve(h.movePath)
			if err != nil {
				return ErrorResult("Unable to prepare patch at %s: %v", h.movePath, err), nil
			}
			res[i].dst = dst
			lockPaths = append(lockPaths, dst)
		}
	}
	defer fsLock(lockPaths...)()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	// Virtual state: absolute path -> content (nil = deleted). Hunks see the
	// effect of earlier hunks in the same patch.
	state := map[string]*string{}
	read := func(abs string) (string, bool, error) {
		if v, ok := state[abs]; ok {
			if v == nil {
				return "", false, fs.ErrNotExist
			}
			return *v, false, nil
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return "", false, err
		}
		return string(b), true, nil
	}
	errText := func(err error) string {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "file does not exist"
		case strings.Contains(err.Error(), "is a directory"):
			return "path is a directory"
		}
		return err.Error()
	}

	var changes []preparedChange
	for i, h := range hunks {
		r := res[i]
		label := fsDisplay(t.paths, r.src)
		switch h.kind {
		case "add":
			content := h.contents
			if content != "" && !strings.HasSuffix(content, "\n") {
				content += "\n"
			}
			state[r.src] = &content
			changes = append(changes, preparedChange{kind: "add", src: r.src, dst: r.src, srcLabel: label, dstLabel: label, content: []byte(content)})
		case "delete":
			if _, _, err := read(r.src); err != nil {
				return ErrorResult("Unable to prepare patch at %s: patch verification failed: Failed to delete %s: %s", h.path, label, errText(err)), nil
			}
			state[r.src] = nil
			changes = append(changes, preparedChange{kind: "delete", src: r.src, srcLabel: label, dstLabel: label})
		default:
			original, fromDisk, err := read(r.src)
			if err != nil {
				return ErrorResult("Unable to prepare patch at %s: patch verification failed: Failed to read file to update %s: %s", h.path, r.src, errText(err)), nil
			}
			text, bom := original, false
			if fromDisk {
				text, bom = fsSplitBOM([]byte(original))
			}
			next, err := deriveUpdate(h.path, h.chunks, text)
			if err != nil {
				return ErrorResult("Unable to prepare patch at %s: patch verification failed: %v", h.path, err), nil
			}
			out := string(fsJoinBOM(next, bom))
			dstLabel := fsDisplay(t.paths, r.dst)
			if r.dst != r.src {
				state[r.src] = nil
			}
			state[r.dst] = &out
			changes = append(changes, preparedChange{kind: "update", src: r.src, dst: r.dst, srcLabel: label, dstLabel: dstLabel, content: []byte(out)})
		}
	}

	var applied []string
	fail := func(op string, err error) (Result, error) {
		msg := fmt.Sprintf("Unable to apply patch: %s: %v", op, err)
		if len(applied) > 0 {
			msg += ". Completed before failure: " + strings.Join(applied, ", ")
		}
		return ErrorResult("%s", msg), nil
	}
	for _, c := range changes {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		switch c.kind {
		case "delete":
			if err := os.Remove(c.src); err != nil {
				return fail("Failed to delete "+c.srcLabel, err)
			}
			applied = append(applied, c.srcLabel)
		case "add":
			if err := fsWriteFile(c.dst, c.content); err != nil {
				return fail("Failed to write "+c.dstLabel, err)
			}
			applied = append(applied, c.dstLabel)
		default:
			mode := os.FileMode(0o644)
			if st, err := os.Stat(c.src); err == nil {
				mode = st.Mode().Perm()
			}
			if err := fsWriteFile(c.dst, c.content); err != nil {
				return fail("Failed to write "+c.dstLabel, err)
			}
			_ = os.Chmod(c.dst, mode)
			if c.dst != c.src {
				if err := os.Remove(c.src); err != nil {
					return fail(fmt.Sprintf("Wrote %s but failed to remove %s", c.dstLabel, c.srcLabel), err)
				}
			}
			applied = append(applied, c.dstLabel)
		}
	}

	var b strings.Builder
	b.WriteString("Success. Updated the following files:")
	files := make([]map[string]string, 0, len(changes))
	for _, c := range changes {
		letter, label := "M", c.dstLabel
		switch c.kind {
		case "add":
			letter = "A"
		case "delete":
			letter = "D"
		}
		fmt.Fprintf(&b, "\n%s %s", letter, label)
		files = append(files, map[string]string{"type": c.kind, "file": label})
	}
	return Result{Text: b.String(), Metadata: map[string]any{"files": files}}, nil
}

// WithPaths returns the tool working in the folder of p.
func (*patchTool) WithPaths(p *Paths) Tool { return &patchTool{paths: p} }
