package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The agent and model last picked are reported when they change and put back
// at the next start, unless a launch flag already chose them.
func TestLastUsedIsReportedAndApplied(t *testing.T) {
	var got []LastUsed
	m := New(Options{OnLastUsed: func(u LastUsed) { got = append(got, u) }})
	m.apply(AgentChosen{Name: "plan"})
	m.apply(AgentChosen{Name: "plan"}) // no change, no report
	if len(got) != 1 || got[0].Agent != "plan" {
		t.Fatalf("reports %+v", got)
	}

	ref := wire.ModelRef{ProviderID: "p", ModelID: "m"}
	st := store.NewState()
	ApplyLastUsed(&st, LastUsed{Agent: "plan", Model: ref, Effort: "high", Recent: []wire.ModelRef{ref}})
	if st.ActiveAgent != "plan" || st.Selection.Model != ref || st.Selection.Effort != "high" || len(st.Recent) != 1 {
		t.Fatalf("state %+v %+v", st.ActiveAgent, st.Selection)
	}

	flag := store.NewState()
	flag.ActiveAgent = "build"
	ApplyLastUsed(&flag, LastUsed{Agent: "plan"})
	if flag.ActiveAgent != "build" {
		t.Fatalf("the launch flag lost: %q", flag.ActiveAgent)
	}
}

// An error shows in the error card with its readable message; esc closes it.
func TestErrorCardShowsReadableMessageAndEscCloses(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	h.Send(store.ToastShown{Level: store.ToastError, At: h.m.nowMS(),
		Text: `{"_tag":"InvalidRequestError","field":"reason","message":"invalid reason: required for ignored"} (POST /api/experimental/findings/{id}/status 400)`})
	f := h.m.render()
	if !strings.Contains(f, "invalid reason: required for ignored") || strings.Contains(f, `"_tag"`) {
		t.Fatalf("card:\n%s", f)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(h.State().Toasts) != 0 || strings.Contains(h.m.render(), "x Error") {
		t.Fatal("esc did not close the error card")
	}
}
