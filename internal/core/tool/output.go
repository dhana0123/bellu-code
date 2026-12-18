package tool

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Limits of the tool output sent to the model, and how long saved full
// outputs are kept.
const (
	DefaultMaxLines = 2000      // tool_output.max_lines
	DefaultMaxBytes = 50 * 1024 // tool_output.max_bytes
	SpillKeep       = 7 * 24 * time.Hour
	// SpillFolder is the folder under the data folder that holds the files.
	SpillFolder = "tool-output"
)

// spillExt marks the files Cleanup may remove.
const spillExt = ".txt"

// Spill cuts tool output that is over either limit and saves the full text
// to a file in Dir, so the model can read the rest with the read tool.
type Spill struct {
	Dir      string // <data>/tool-output, mode 0700, files 0600
	MaxLines int
	MaxBytes int
}

// SpillFile describes a saved full output. It is stored on the tool part.
type SpillFile struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
	Bytes int    `json:"bytes"`
}

// Map returns f in the form stored in part data.
func (f SpillFile) Map() map[string]any {
	return map[string]any{"path": f.Path, "lines": f.Lines, "bytes": f.Bytes}
}

func (s Spill) limits() (lines, bytes int) {
	lines, bytes = s.MaxLines, s.MaxBytes
	if lines <= 0 {
		lines = DefaultMaxLines
	}
	if bytes <= 0 {
		bytes = DefaultMaxBytes
	}
	return lines, bytes
}

// splitLines returns the lines of text. A final newline ends the last line
// and does not start a new one.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// Fit returns text unchanged when it is within both limits. Otherwise it
// writes the full text to a file in Dir and returns the first whole lines
// that fit both limits followed by a notice with the shown range, the total
// line count and the path. When the file cannot be written the text is cut
// all the same, the notice says so and the error is returned.
func (s Spill) Fit(callID, text string) (string, error) {
	out, _, err := s.Cut(callID, text)
	return out, err
}

// Cut is Fit that also returns the saved file, or nil when the text was not
// cut or the file could not be written.
func (s Spill) Cut(callID, text string) (string, *SpillFile, error) {
	maxLines, maxBytes := s.limits()
	lines := splitLines(text)
	if len(lines) <= maxLines && len(text) <= maxBytes {
		return text, nil, nil
	}
	kept, size := 0, 0
	for _, l := range lines {
		if kept == maxLines {
			break
		}
		n := len(l)
		if kept > 0 {
			n++ // the newline before this line
		}
		if size+n > maxBytes {
			break
		}
		size += n
		kept++
	}
	shown := "no lines"
	if kept > 0 {
		shown = fmt.Sprintf("lines 1-%d", kept)
	}
	head := text[:size]
	path, err := s.save(callID, text)
	var notice string
	var file *SpillFile
	if err != nil {
		notice = fmt.Sprintf("[Output cut: showing %s of %d. The full output was not saved (%v).]", shown, len(lines), err)
	} else {
		file = &SpillFile{Path: path, Lines: len(lines), Bytes: len(text)}
		notice = fmt.Sprintf("[Output cut: showing %s of %d. The full output is saved in %s; open it with the read tool and an offset to see the rest, or search it with grep.]", shown, len(lines), path)
	}
	if head == "" {
		return notice, file, err
	}
	return head + "\n\n" + notice, file, err
}

// save writes text to a new file in Dir and returns its path.
func (s Spill) save(callID, text string) (string, error) {
	if s.Dir == "" {
		return "", errors.New("no output folder")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	// The random tail keeps call ids that repeat across sessions apart.
	name := safeName(callID) + "-" + hex.EncodeToString(rnd[:]) + spillExt
	path := filepath.Join(s.Dir, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// safeName keeps the letters, digits, '-' and '_' of a call id, at most 64.
func safeName(id string) string {
	var b strings.Builder
	for _, r := range id {
		if b.Len() == 64 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "call"
	}
	return b.String()
}

// Cleanup removes saved outputs last changed more than SpillKeep before now.
// A missing Dir is not an error. serve runs it at start and every hour.
func (s Spill) Cleanup(now time.Time) error {
	if s.Dir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := now.Add(-SpillKeep)
	var errs []error
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), spillExt) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(s.Dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
