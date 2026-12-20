package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// outsideChanges lists the files outside the session folder that the
// session's completed edit and write calls changed, in the order they were
// first changed. Snapshots cover only the session folder, so each patch is
// built from the calls themselves: an edit gives a hunk of the replaced text,
// a write gives the written text. With turn set only that turn's calls count.
func (c *Core) outsideChanges(sess session.Session, msgs []session.MessageWithParts, turn string) []snapshot.FileChange {
	root := sess.Directory
	if paths, err := c.resolveSessionRoot(sess); err == nil {
		root = paths.Root()
	}
	type change struct {
		hunks      []string
		add, del   int
		wroteWhole bool
	}
	var order []string
	byPath := map[string]*change{}
	for _, m := range msgs {
		if turn != "" && m.Message.TurnID != turn {
			continue
		}
		for _, part := range m.Parts {
			if part.Type != "tool" {
				continue
			}
			var d struct {
				Tool   string `json:"tool"`
				Status string `json:"status"`
				Input  struct {
					Path       string `json:"path"`
					OldString  string `json:"oldString"`
					NewString  string `json:"newString"`
					ReplaceAll bool   `json:"replaceAll"`
					Content    string `json:"content"`
				} `json:"input"`
			}
			if json.Unmarshal(part.Data, &d) != nil || d.Status != "completed" || d.Input.Path == "" || (d.Tool != "edit" && d.Tool != "write") {
				continue
			}
			p := d.Input.Path
			if !filepath.IsAbs(p) {
				p = filepath.Join(root, p)
			}
			p = realPath(p)
			if withinRoot(root, p) {
				continue // the snapshot diff already covers it
			}
			ch := byPath[p]
			if ch == nil {
				ch = &change{}
				byPath[p] = ch
				order = append(order, p)
			}
			if d.Tool == "write" {
				lines := splitLines(d.Input.Content)
				ch.hunks = []string{hunk(0, nil, 1, lines)}
				ch.add, ch.del, ch.wroteWhole = len(lines), 0, true
				continue
			}
			oldL, newL := splitLines(d.Input.OldString), splitLines(d.Input.NewString)
			at := lineOf(p, d.Input.NewString)
			ch.hunks = append(ch.hunks, hunk(at, oldL, at, newL))
			ch.add += len(newL)
			ch.del += len(oldL)
		}
	}
	out := make([]snapshot.FileChange, 0, len(order))
	for _, p := range order {
		ch := byPath[p]
		header := "--- a" + p + "\n+++ b" + p + "\n"
		status := "modified"
		if ch.wroteWhole && ch.del == 0 {
			status = "added"
		}
		out = append(out, snapshot.FileChange{
			Path: filepath.ToSlash(p), Status: status, Additions: ch.add, Deletions: ch.del,
			Patch: header + strings.Join(ch.hunks, ""), Outside: true,
		})
	}
	return out
}

// hunk is one unified-diff hunk replacing oldL at line oldAt with newL at line
// newAt. Line 0 means "before the first line" (an empty side).
func hunk(oldAt int, oldL []string, newAt int, newL []string) string {
	if len(oldL) == 0 {
		oldAt = max(0, oldAt-1)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldAt, len(oldL), newAt, len(newL))
	for _, l := range oldL {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range newL {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

// splitLines splits text into lines without the final newline; "" has none.
func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// lineOf is the 1-based line where text starts in the file now, or 1 when the
// file cannot be read (up to 1 MiB) or the text is not in it.
func lineOf(path, text string) int {
	if text == "" {
		return 1
	}
	f, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, sessionFileMaxBytes))
	if err != nil {
		return 1
	}
	i := strings.Index(string(buf), text)
	if i < 0 {
		return 1
	}
	return strings.Count(string(buf[:i]), "\n") + 1
}
