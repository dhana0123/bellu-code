package timeline

import (
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Feature: bellu-code-tui, Property 90: The Turn_Footer follows the turn and the width
// **Validates: Requirements 22.21, 22.22, 22.23**
func TestPropTurnFooterFollowsTurnAndWidth(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	prof := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	termtest.Check(t, func(t *rapid.T) {
		userAt := int64(rapid.IntRange(1, 1_000_000).Draw(t, "userCreated"))
		n := rapid.IntRange(1, 3).Draw(t, "assistants")
		msgs := []*store.MessageState{{Meta: wire.Message{ID: "u", Role: "user", TurnID: "t", TimeCreated: userAt}}}
		tools := 0
		var lastDone int64
		for i := 0; i < n; i++ {
			created := userAt + int64(rapid.IntRange(0, 50_000).Draw(t, "created"))
			// The completion may precede the user message: the turn then has no footer.
			done := created + rapid.Int64Range(-userAt, 7_000_000).Draw(t, "done")
			if done <= 0 {
				done = 1
			}
			meta := wire.Message{
				ID: "a" + strconv.Itoa(i), Role: "assistant", TurnID: "t", Agent: "build", ModelID: "zmodel",
				TimeCreated: created, TimeCompleted: done,
			}
			if i == n-1 && rapid.Bool().Draw(t, "aborted") {
				meta.Outcome = "aborted"
			}
			var parts []store.PartState
			for j, nt := 0, rapid.IntRange(0, 4).Draw(t, "tools"); j < nt; j++ {
				parts = append(parts, store.PartState{Part: wire.Part{ID: meta.ID + "t" + strconv.Itoa(j), Type: wire.PartTool, Data: []byte(`{"tool":"read","status":"completed"}`)}})
			}
			parts = append(parts, store.PartState{Part: wire.Part{ID: meta.ID + "x", Type: "text", Data: []byte(`{"text":"yo"}`)}})
			tools += len(parts) - 1
			lastDone = done
			msgs = append(msgs, &store.MessageState{Meta: meta, Parts: parts})
		}
		last := msgs[len(msgs)-1].Meta
		info, has := TurnInfos(msgs, nil)[last.ID]
		wantDur := lastDone - userAt
		if has != (wantDur >= 0) {
			t.Fatalf("footer present = %v with duration %d", has, wantDur)
		}
		if !has {
			return
		}
		if info.DurationMs != wantDur || info.DurationMs < 0 {
			t.Fatalf("duration %d, want %d", info.DurationMs, wantDur)
		}
		if info.Tools != tools {
			t.Fatalf("tools %d, want %d", info.Tools, tools)
		}
		if info.Interrupted != (last.Outcome == "aborted") {
			t.Fatalf("interrupted = %v with outcome %q", info.Interrupted, last.Outcome)
		}
		info.Level = "basic"
		width := rapid.IntRange(12, 140).Draw(t, "width")
		lines := TurnFooter(info, width, prof, 1)
		for _, l := range lines {
			if render.Width(l) > width {
				t.Fatalf("line wider than %d: %q", width, tfPlain([]string{l}))
			}
		}
		all := tfPlain(lines)
		if got := strings.Contains(all, "zmodel"); got != (width >= 28) {
			t.Fatalf("width %d: model shown = %v in %q", width, got, all)
		}
		if got := strings.Contains(all, FooterDuration(info.DurationMs)); got != (width < 28 || width >= 36) {
			t.Fatalf("width %d: duration %q shown = %v in %q", width, FooterDuration(info.DurationMs), got, all)
		}
		if got := strings.Contains(all, "interrupted"); got != (last.Outcome == "aborted") {
			t.Fatalf("width %d: interrupted shown = %v in %q", width, got, all)
		}
	})
}
