package session

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func wideEdit(text string) wire.MessageWithParts {
	data, _ := json.Marshal(map[string]any{"tool": "edit", "status": "completed",
		"input": map[string]string{"filePath": "a.go", "oldString": "old", "newString": text}})
	msg := textMsg("m1", "s1", "assistant", 1, "editing")
	msg.Parts = append(msg.Parts, wire.Part{ID: "t1", MessageID: "m1", SessionID: "s1", Type: "tool", CallID: "c1", Data: data})
	return msg
}

// The timeline diff of a tool row follows the diff_wrap preference and the
// alt+/ toggle repaints it (Requirement 21.123).
func TestTimelineToolDiffWrapFollowsToggle(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12)
	r := newRig(t, 90, 30, wideEdit(long))
	r.run(keys.ActToggleTools) // the edit card opens to show its diff
	sq := func() string {
		return regexp.MustCompile(`\s+`).ReplaceAllString(r.screen(), "")
	}
	if got := sq(); !strings.Contains(got, long[:30]) {
		t.Fatalf("edit row not shown:\n%s", r.screen())
	}
	// Wrapping is on by default: the whole line is on screen, over several rows.
	if got := sq(); !strings.Contains(got, long) {
		t.Fatalf("wrap on must show the whole line:\n%s", r.screen())
	}
	r.run(keys.ActToggleDiffWrap)
	if r.h.State().Prefs.Bool("diff_wrap") {
		t.Fatal("alt+/ did not turn diff_wrap off")
	}
	if got := sq(); strings.Contains(got, long) || !strings.Contains(r.screen(), render.Ellipsis) {
		t.Fatalf("wrap off must cut the line:\n%s", r.screen())
	}
	r.run(keys.ActToggleDiffWrap)
	if got := sq(); !strings.Contains(got, long) {
		t.Fatalf("wrap back on must show the whole line:\n%s", r.screen())
	}
}
