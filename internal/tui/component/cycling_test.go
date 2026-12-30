package component

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func ref(id string) wire.ModelRef { return wire.ModelRef{ProviderID: "pr", ModelID: id} }

func withRecent(ids ...string) func(*store.State) {
	return func(s *store.State) {
		s.ActiveAgent = "build"
		for _, id := range ids {
			s.Recent = append(s.Recent, ref(id))
		}
		if len(ids) > 0 {
			s.Selection.Model = ref(ids[0])
		}
	}
}

// Requirements 6.1, 6.2: next and previous agent in the Core's order with
// wrap-around, in the Home_View and the Session_View. Sub-agents are skipped.
func TestAgentCyclingWrapsInBothViews(t *testing.T) {
	for name, o := range map[string]rigOpts{"home": {init: withRecent()}, "session": {route: session1(), init: withRecent()}} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, o)
			steps := []struct {
				shift bool
				want  string
			}{{false, "plan"}, {false, "build"}, {true, "plan"}, {true, "build"}}
			for i, s := range steps {
				if s.shift {
					r.agentPrev()
				} else {
					r.agentNext()
				}
				if got := r.h.State().ActiveAgent; got != s.want {
					t.Fatalf("step %d: active agent %q, want %q", i, got, s.want)
				}
				r.want(map[string]string{"plan": "Secure Plan", "build": "Secure Build"}[s.want])
				r.wantNot("Agent: ")
			}
		})
	}
}

func TestAgentShownInSessionHeaderAfterCycling(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: withRecent()})
	r.agentNext()
	r.want("Secure Plan") // the agent chip of the Composer; no toast
}

func TestFewerThanTwoAgentsKeepTheActiveAgent(t *testing.T) {
	r := newRig(t, rigOpts{init: withRecent()})
	r.core.agents = r.core.agents[:1]
	r.agentNext()
	r.agentPrev()
	if got := r.h.State().ActiveAgent; got != "build" {
		t.Fatalf("active agent %q", got)
	}
	r.wantNot("Agent:")
}

// Requirements 6.7, 6.8: the recent models cycle forward and backward with
// wrap-around and the header shows the new model.
func TestRecentModelCyclingForwardBackward(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: withRecent("m1", "m2", "m3")})
	order := []string{"m2", "m3", "m1"}
	for _, want := range order {
		r.recentNext()
		if got := r.h.State().Selection.Model; got != ref(want) {
			t.Fatalf("forward: model %v, want %s", got, want)
		}
	}
	r.recentPrev()
	if got := r.h.State().Selection.Model; got != ref("m3") {
		t.Fatalf("backward: model %v", got)
	}
	r.want("Model Three")
}

func TestCycleRecentWithOneModelShowsNotice(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: withRecent("m1")})
	r.recentNext()
	r.want("No other recent model exists.")
	if got := r.h.State().Selection.Model; got != ref("m1") {
		t.Fatalf("model changed to %v", got)
	}
}

// Requirement 6.14: cycling to a model that lacks the current effort picks the
// nearest level and names both.
func TestCycleKeepsEffortOrFallsBackWithNotice(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: func(s *store.State) {
		withRecent("m2", "m3")(s)
		s.Selection.Effort = "medium"
	}})
	r.recentNext() // m3 has no effort levels: effort stays
	if got := r.h.State().Selection.Effort; got != "medium" {
		t.Fatalf("effort %q", got)
	}
	r2 := newRig(t, rigOpts{route: session1(), init: func(s *store.State) {
		withRecent("m1", "m2")(s)
		s.Selection.Effort = "high"
	}})
	r2.recentNext() // m2 supports low and medium: high falls back to medium
	if got := r2.h.State().Selection.Effort; got != "medium" {
		t.Fatalf("effort %q", got)
	}
	r2.want(`"high"`, `"medium"`)
}

// Requirements 6.3, 6.6, 6.11, WSS-005: the model and effort chosen in the
// dialog are used for the next prompt and shown in the header.
func TestChosenModelAndEffortAreSentWithThePrompt(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: func(s *store.State) { s.Selection.Effort = "high" }})
	r.leader('m')
	r.want("Select model")
	r.typ("Model Two")
	r.enter()
	if sel := r.h.State().Selection; sel.Model != ref("m2") || sel.Effort != "medium" {
		t.Fatalf("selection %+v", sel)
	}
	r.want("Model Two", `"high"`)
	r.typ("go")
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || ps[0].Model == nil || *ps[0].Model != ref("m2") || ps[0].ReasoningEffort != "medium" {
		t.Fatalf("prompt did not carry the selection: %+v", ps)
	}
}

// Requirements 6.9, 6.11: the effort control lists the supported levels; the
// chosen level is used for later prompts.
func TestEffortControlChoiceIsSentWithThePrompt(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.leader('m')
	r.typ("Model One")
	r.press('e', tea.ModCtrl)
	r.want("Effort: Model One", "low", "medium", "high")
	r.wantNot("xhigh")
	r.down() // medium
	r.down() // high
	r.enter()
	r.typ("hi")
	r.enter()
	ps := r.prompts()
	if len(ps) != 1 || ps[0].ReasoningEffort != "high" {
		t.Fatalf("effort not sent: %+v", ps)
	}
}

// Requirement 6.15: a failed model list shows an error, keeps the current
// model and effort, and can be retried.
func TestModelListFailureKeepsSelectionAndRetries(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), init: func(s *store.State) {
		s.Selection = store.ModelSelection{Model: ref("m1"), Effort: "low"}
	}})
	r.core.failWith("GET", "/api/model", 500, "catalog down")
	r.leader('m')
	r.want("Could not load models", "catalog down")
	r.core.clearFail()
	r.press('r', tea.ModCtrl)
	r.want("Model One")
	if sel := r.h.State().Selection; sel.Model != ref("m1") || sel.Effort != "low" {
		t.Fatalf("selection changed: %+v", sel)
	}
}
