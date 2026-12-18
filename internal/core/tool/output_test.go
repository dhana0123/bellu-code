package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func TestFitWithinLimitsUnchanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	s := Spill{Dir: dir, MaxLines: 3, MaxBytes: 100}
	for _, text := range []string{"", "a", "a\nb\nc", "a\nb\nc\n"} {
		got, err := s.Fit("c1", text)
		if err != nil || got != text {
			t.Fatalf("Fit(%q) = %q, %v", text, got, err)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("a folder was made for output within the limits: %v", err)
	}
}

func TestCutByLinesSavesFullText(t *testing.T) {
	dir := t.TempDir()
	text := "1\n2\n3\n4\n5\n"
	got, file, err := Spill{Dir: dir, MaxLines: 2, MaxBytes: 1000}.Cut("call/../x", text)
	if err != nil || file == nil {
		t.Fatalf("Cut: %v %v", file, err)
	}
	if !strings.HasPrefix(got, "1\n2\n\n[Output cut: showing lines 1-2 of 5.") || !strings.Contains(got, file.Path) {
		t.Fatalf("got %q", got)
	}
	if filepath.Dir(file.Path) != dir || strings.Contains(filepath.Base(file.Path), "/") {
		t.Fatalf("file %s is not directly in %s", file.Path, dir)
	}
	b, _ := os.ReadFile(file.Path)
	if string(b) != text || file.Lines != 5 || file.Bytes != len(text) {
		t.Fatalf("file = %q %+v", b, file)
	}
	info, _ := os.Stat(file.Path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	m, _ := json.Marshal(file.Map())
	if !strings.Contains(string(m), `"lines":5`) {
		t.Fatalf("map = %s", m)
	}
}

func TestCutByBytesAndLongFirstLine(t *testing.T) {
	got, _ := Spill{Dir: t.TempDir(), MaxLines: 100, MaxBytes: 5}.Fit("c", "abc\ndef\n")
	if !strings.HasPrefix(got, "abc\n\n[Output cut: showing lines 1-1 of 2.") {
		t.Fatalf("got %q", got)
	}
	got, _ = Spill{Dir: t.TempDir(), MaxLines: 100, MaxBytes: 5}.Fit("c", strings.Repeat("x", 10))
	if !strings.HasPrefix(got, "[Output cut: showing no lines of 1.") {
		t.Fatalf("got %q", got)
	}
}

func TestCutWhenSaveFails(t *testing.T) {
	// A file where the folder should be makes the save fail.
	blocker := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got, file, err := Spill{Dir: blocker, MaxLines: 1, MaxBytes: 100}.Cut("c", "a\nb\n")
	if err == nil || file != nil {
		t.Fatalf("expected a save error, got %v %v", file, err)
	}
	if !strings.HasPrefix(got, "a\n\n[Output cut: showing lines 1-1 of 2. The full output was not saved") {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupRemovesOldFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := mk("old.txt", SpillKeep+time.Minute)
	fresh := mk("fresh.txt", SpillKeep-time.Minute)
	other := mk("keep.dat", SpillKeep+time.Hour)
	if err := (Spill{Dir: dir}).Cleanup(now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old file kept")
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed", p)
		}
	}
	if err := (Spill{Dir: filepath.Join(dir, "missing")}).Cleanup(now); err != nil {
		t.Fatalf("missing folder: %v", err)
	}
}

func TestReadToolOpensSpillWithoutAsk(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	p, err := NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	spill := filepath.Join(data, SpillFolder)
	if err := p.AddReadable(spill); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]string{"path": filepath.Join(spill, "a.txt")})
	tg, err := NewRead(p).Target(in)
	if err != nil || tg.Outside {
		t.Fatalf("read target = %+v %v", tg, err)
	}
	tg, err = NewWrite(p).Target(in)
	if err != nil || !tg.Outside {
		t.Fatalf("write target = %+v %v, want outside", tg, err)
	}
}

// Feature: bellu-agent-parity, Property 15: Output spill keeps the full text
//
// **Validates: Requirements 10.1, 10.2, 10.3**
func TestPropertySpillKeepsFullText(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		maxLines := rapid.IntRange(1, 20).Draw(rt, "maxLines")
		maxBytes := rapid.IntRange(1, 200).Draw(rt, "maxBytes")
		lines := rapid.SliceOfN(rapid.StringMatching(`[a-zé ]{0,30}`), 0, 40).Draw(rt, "lines")
		text := strings.Join(lines, "\n")
		if rapid.Bool().Draw(rt, "trailingNewline") && text != "" {
			text += "\n"
		}
		dir := filepath.Join(t.TempDir(), "o")
		got, file, err := Spill{Dir: dir, MaxLines: maxLines, MaxBytes: maxBytes}.Cut("call_1", text)
		if err != nil {
			rt.Fatalf("Cut: %v", err)
		}
		total := len(splitLines(text))
		if total <= maxLines && len(text) <= maxBytes {
			if got != text || file != nil {
				rt.Fatalf("within limits but changed: %q -> %q", text, got)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				rt.Fatal("file written for output within limits")
			}
			return
		}
		if file == nil {
			rt.Fatal("cut without a file")
		}
		i := strings.LastIndex(got, "[Output cut: ")
		if i < 0 {
			rt.Fatalf("no notice in %q", got)
		}
		head := strings.TrimSuffix(got[:i], "\n\n")
		if !strings.HasPrefix(text, head) || len(head) > maxBytes || len(splitLines(head)) > maxLines {
			rt.Fatalf("head %q breaks the limits or is not a prefix of %q", head, text)
		}
		if head != "" && len(head) < len(text) && text[len(head)] != '\n' {
			rt.Fatalf("head %q does not end on a whole line", head)
		}
		b, err := os.ReadFile(file.Path)
		if err != nil || string(b) != text {
			rt.Fatalf("file %q, want %q (%v)", b, text, err)
		}
	})
}
