package session

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// cellOf returns the row and the rune column of the first sub in the screen.
func chipCellOf(r *rig, sub string) (int, int) {
	for y, l := range strings.Split(r.screen(), "\n") {
		if i := strings.Index(l, sub); i >= 0 {
			return y, len([]rune(l[:i]))
		}
	}
	return -1, -1
}

func TestComposerChipsOpenAgentAndModelDialogs(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.screen()
	env := app.Env{State: r.h.State()}
	want := map[string]keys.Action{"agent": keys.ActAgentList, "model": keys.ActModelList, "attach": keys.ActPalette}
	if len(r.v.chips) != 3 || r.v.chipY < 0 {
		t.Fatalf("chips not recorded: %+v at %d", r.v.chips, r.v.chipY)
	}
	for _, c := range r.v.chips {
		out := r.v.Mouse(env, dialogs.Mouse{X: r.v.chipX + c.X0, Y: r.v.chipY})
		if len(out.Msgs) != 1 || out.Msgs[0] != (app.RunAction{Action: want[c.Kind]}) {
			t.Fatalf("click on the %s chip: %+v", c.Kind, out.Msgs)
		}
	}
}

func TestSidebarCloseAndOpenButtons(t *testing.T) {
	r := newRigPrefs(t, 160, 40, map[string]any{prefs.KeySessionHeader: true}, textMsg("m1", "s1", "user", 1, "hello"))
	r.want(t, "New session", "✕")
	y, x := chipCellOf(r, "✕")
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.wantNot(t, "Security")
	y, x = chipCellOf(r, "☰")
	if y < 0 {
		t.Fatalf("no ☰ button with the sidebar closed:\n%s", r.screen())
	}
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.want(t, "Security")
}
