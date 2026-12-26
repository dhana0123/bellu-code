package store

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func TestNewState(t *testing.T) {
	s := NewState()
	if s.Conn != ConnReconnecting || s.Route.Kind != RouteHome || s.Sessions == nil || s.Pending == nil {
		t.Fatalf("unexpected initial state: %+v", s)
	}
	if s.OpenSession() != nil || s.Connected() {
		t.Fatal("no open session and not connected expected")
	}
	if s.SessionStatus("x") != AgentIdle || s.Busy("x") {
		t.Fatal("unknown session is idle")
	}
}

func TestNewEffect(t *testing.T) {
	e := NewEffect(EffLoadMessages, "session_id", "s1")
	if !reflect.DeepEqual(e, Effect{Kind: EffLoadMessages, Args: map[string]string{"session_id": "s1"}}) {
		t.Fatalf("got %+v", e)
	}
	if NewEffect(EffQuit).Args != nil {
		t.Fatal("no args expected")
	}
}

func TestSelectors(t *testing.T) {
	s := NewState()
	s.Route = Route{Kind: RouteSession, SessionID: "a"}
	ref := wire.ModelRef{ProviderID: "p", ModelID: "m"}
	s.Models.Models = []wire.ModelEntry{{ProviderID: "p", ModelID: "m", ContextLimit: 1000}}
	s.Sessions["a"] = &SessionState{
		Meta:     wire.SessionInfo{Model: &ref, TokensInput: 250},
		Order:    []string{"2", "1", "gone"},
		Messages: map[string]*MessageState{"1": {}, "2": {}},
	}
	if s.OpenSession() == nil {
		t.Fatal("open session expected")
	}
	if n := len(s.OpenSession().OrderedMessages()); n != 2 {
		t.Fatalf("ordered messages = %d", n)
	}
	if p := s.ContextPercent("a"); p != 25 {
		t.Fatalf("context percent = %d", p)
	}
	s.Sessions["a"].Meta.TokensInput = 5000
	if p := s.ContextPercent("a"); p != 100 {
		t.Fatalf("clamp = %d", p)
	}
	s.Prompts.Permissions = []wire.PermissionRequest{{ID: "1"}, {ID: "2"}}
	if r, _ := s.FirstPermission(); r.ID != "1" {
		t.Fatal("FIFO head expected")
	}
	if _, ok := s.TopDialog(); ok {
		t.Fatal("no dialog")
	}
}

func TestThinkingModeCycle(t *testing.T) {
	m := ThinkShown
	var seq []string
	for i := 0; i < 4; i++ {
		seq = append(seq, m.String())
		m = m.Next()
	}
	if got := strings.Join(seq, ","); got != "shown,collapsed,hidden,shown" {
		t.Fatalf("cycle %s", got)
	}
}
