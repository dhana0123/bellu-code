package shell

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"
)

func newOut(t *testing.T) *outFile {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return &outFile{f: f}
}

// writeChunks writes s in chunks of the given size.
func writeChunks(o *outFile, s string, chunk int) {
	for i := 0; i < len(s); i += chunk {
		j := i + chunk
		if j > len(s) {
			j = len(s)
		}
		_, _ = o.Write([]byte(s[i:j]))
	}
}

// Feature: timeline-opencode-followups, Property 5: Output paging reconstructs the stream
// **Validates: Requirements 4.3**
func TestPropertyOutputPaging(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		stream := rapid.String().Draw(rt, "stream")
		// A page must hold at least one full rune (UTFMax bytes) to advance.
		limit := rapid.IntRange(utf8.UTFMax, 64).Draw(rt, "limit")
		chunk := rapid.IntRange(1, 17).Draw(rt, "chunk")
		o := newOut(t)
		writeChunks(o, stream, chunk)
		size := o.size()
		if size != int64(len(stream)) {
			rt.Fatalf("size %d != %d", size, len(stream))
		}
		var got strings.Builder
		cur := int64(0)
		for cur < size {
			p := o.read(&cur, limit)
			if !utf8.ValidString(p.Output) {
				rt.Fatalf("invalid UTF-8 page %q", p.Output)
			}
			if p.Cursor <= cur {
				rt.Fatalf("cursor did not advance: %d -> %d", cur, p.Cursor)
			}
			if len(p.Output) > limit {
				rt.Fatalf("page %d > limit %d", len(p.Output), limit)
			}
			got.WriteString(p.Output)
			cur = p.Cursor
		}
		if got.String() != stream {
			rt.Fatalf("reconstructed %q != %q", got.String(), stream)
		}
	})
}

// Feature: timeline-opencode-followups, Property 6: Retention keeps the tail
// **Validates: Requirements 4.4, 4.5**
func TestPropertyRetentionKeepsTail(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		unit := rapid.StringN(1, 40, 40).Draw(rt, "unit")
		total := rapid.IntRange(DisplayLimit+1, DisplayLimit+700000).Draw(rt, "total")
		chunk := rapid.IntRange(4096, 70000).Draw(rt, "chunk")
		stream := strings.Repeat(unit, total/len(unit)+1)[:total]
		o := newOut(t)
		writeChunks(o, stream, chunk)

		if o.size() != int64(total) {
			rt.Fatalf("size %d != %d", o.size(), total)
		}
		if o.length > DisplayLimit {
			rt.Fatalf("retained %d > cap", o.length)
		}
		kept := make([]byte, o.length)
		if _, err := o.f.ReadAt(kept, 0); err != nil {
			rt.Fatal(err)
		}
		if string(kept) != stream[o.base:] || o.base+o.length != int64(total) {
			rt.Fatalf("retained content is not the stream suffix (base %d)", o.base)
		}
		zero := int64(0)
		p := o.read(&zero, ReadLimit)
		if !p.Truncated || p.Size != int64(total) {
			rt.Fatalf("page %+v", p)
		}
		start := p.Cursor - int64(len(p.Output))
		if start < o.base || start >= o.base+utf8.UTFMax {
			rt.Fatalf("start %d not at retained start %d", start, o.base)
		}
		if p.Output != stream[start:p.Cursor] {
			rt.Fatal("page is not a slice of the stream at its offsets")
		}
	})
}

// Feature: timeline-opencode-followups, Property 7: Notification text is bounded and complete
// **Validates: Requirements 5.1, 5.4**
func TestPropertyNoticeText(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		cmd := rapid.StringMatching(`[a-z0-9 ./-]{1,40}`).Draw(rt, "cmd")
		code := rapid.IntRange(-1, 255).Draw(rt, "code")
		unit := rapid.StringN(1, 30, 30).Draw(rt, "unit")
		n := rapid.IntRange(0, 3*NoticeLimit).Draw(rt, "n")
		output := strings.Repeat(unit, n/len(unit)+1)
		output = output[:n]
		for !utf8.ValidString(output) { // cut the generated output at a rune boundary
			output = output[:len(output)-1]
		}
		info := Info{ID: "shl_abcdef123456", Command: cmd, ExitCode: &code, Status: StatusExited}
		text := NoticeText(info, output)
		for _, want := range []string{info.ID, cmd, fmt.Sprintf("Exit code: %d\n", code)} {
			if !strings.Contains(text, want) {
				rt.Fatalf("text lacks %q", want)
			}
		}
		const marker = "\nOutput (last "
		i := strings.Index(text, marker)
		j := strings.Index(text[i:], "):\n")
		if i < 0 || j < 0 {
			rt.Fatal("no output marker")
		}
		embedded := text[i+j+len("):\n"):]
		if len(embedded) > NoticeLimit {
			rt.Fatalf("embedded %d > %d", len(embedded), NoticeLimit)
		}
		if !strings.HasSuffix(output, embedded) || !utf8.ValidString(embedded) {
			rt.Fatal("embedded output is not a valid suffix of the output")
		}
		if len(output) <= NoticeLimit && embedded != output {
			rt.Fatal("short output must be kept whole")
		}
		if len(output) > NoticeLimit && len(embedded) <= NoticeLimit-utf8.UTFMax {
			rt.Fatalf("cut too much: kept %d", len(embedded))
		}
	})
}
