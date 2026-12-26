package store

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func TestUpsertPermissionReplacesInPlace(t *testing.T) {
	a := wire.PermissionRequest{ID: "a", SessionID: "s1", Tool: "x"}
	b := wire.PermissionRequest{ID: "b", SessionID: "s2"}
	l, _ := UpsertPermission(nil, a)
	l, _ = UpsertPermission(l, b)
	l, rep := UpsertPermission(l, wire.PermissionRequest{ID: "a", SessionID: "s1", Tool: "y"})
	if !rep || len(l) != 2 || l[0].Tool != "y" || l[1].ID != "b" {
		t.Fatalf("got %+v rep=%v", l, rep)
	}
	q, rep := UpsertQuestion(nil, wire.QuestionRequest{ID: "q"})
	if rep || len(q) != 1 {
		t.Fatal("question append")
	}
	c := PendingCounts(PromptQueues{Permissions: l, Questions: []wire.QuestionRequest{{ID: "q", SessionID: "s1"}}})
	if c["s1"] != 2 || c["s2"] != 1 || len(c) != 2 {
		t.Fatalf("counts %v", c)
	}
}

func TestToasts(t *testing.T) {
	var l []Toast
	l = AddToast(l, Toast{ID: 1, Level: ToastError})
	l = AddToast(l, Toast{ID: 2, Level: ToastInfo, ExpiresAt: 5000})
	l = AddToast(l, Toast{ID: 3, Level: ToastInfo, ExpiresAt: 6000})
	l = AddToast(l, Toast{ID: 4, Level: ToastError})
	if len(l) != 3 || l[0].ID != 1 || l[1].ID != 3 || l[2].ID != 4 {
		t.Fatalf("got %+v", l)
	}
	l = ExpireToasts(l, 10000)
	if len(l) != 2 || l[0].ID != 1 || l[1].ID != 4 {
		t.Fatalf("expire %+v", l)
	}
	if n := len([]rune(ErrorToastText(strings.Repeat("é", 500)))); n != 200 {
		t.Fatalf("len %d", n)
	}
	if ErrorToastText("short") != "short" {
		t.Fatal("short changed")
	}
}

func TestShouldNotify(t *testing.T) {
	if !ShouldNotify(true, false) || ShouldNotify(true, true) || ShouldNotify(false, false) {
		t.Fatal("gating")
	}
}

func TestCycling(t *testing.T) {
	ag := []wire.AgentEntry{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	if CycleAgent(ag, "c", 1) != "a" || CycleAgent(ag, "a", -1) != "c" || CycleAgent(ag, "a", 1) != "b" {
		t.Fatal("agent wrap")
	}
	if CycleAgent(ag[:1], "a", 1) != "a" || CycleAgent(nil, "z", -1) != "z" {
		t.Fatal("agent <2")
	}
	m := func(i string) wire.ModelRef { return wire.ModelRef{ProviderID: "p", ModelID: i} }
	r := []wire.ModelRef{m("1"), m("2")}
	if n, ok := CycleRecentModel(r, m("2")); !ok || n != m("1") {
		t.Fatal("model wrap")
	}
	if n, ok := CycleRecentModel(r[:1], m("1")); ok || n != m("1") {
		t.Fatal("model <2")
	}
}

func TestNearestEffort(t *testing.T) {
	cases := []struct {
		sup     []string
		cur     string
		want    string
		changed bool
	}{
		{[]string{"low", "high"}, "medium", "low", true}, // tie -> lower
		{[]string{"low", "high"}, "high", "high", false},
		{[]string{"low", "medium"}, "max", "medium", true},
		{[]string{"high", "xhigh"}, "low", "high", true},
		{nil, "low", "low", false},
	}
	for _, c := range cases {
		got := NearestEffort(c.sup, c.cur)
		if got.Level != c.want || got.Changed != c.changed {
			t.Errorf("%v %s: %+v", c.sup, c.cur, got)
		}
		if c.changed && (!strings.Contains(got.Notice, c.cur) || !strings.Contains(got.Notice, c.want)) {
			t.Errorf("notice %q", got.Notice)
		}
	}
}

func TestValidateTitle(t *testing.T) {
	if v, err := ValidateTitle("  hi  "); err != nil || v != "hi" {
		t.Fatal(v, err)
	}
	if _, err := ValidateTitle(" \t"); err != ErrTitleEmpty {
		t.Fatal(err)
	}
	if _, err := ValidateTitle(strings.Repeat("x", 201)); err != ErrTitleTooLong {
		t.Fatal(err)
	}
	if _, err := ValidateTitle(strings.Repeat("é", 200)); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptPress(t *testing.T) {
	st, a := InterruptPress(InterruptState{}, false, 0)
	if a != InterruptNone {
		t.Fatal("idle")
	}
	st, a = InterruptPress(st, true, 1000)
	if a != InterruptRequest {
		t.Fatal("first")
	}
	if _, a = InterruptPress(st, true, 3000); a != InterruptConfirm {
		t.Fatal("second within 2s")
	}
	if _, a = InterruptPress(st, true, 3001); a != InterruptRequest {
		t.Fatal("after window")
	}
}

func TestChildNav(t *testing.T) {
	n := []SessionNode{{"r", "", 1}, {"c2", "r", 3}, {"c1", "r", 2}, {"g", "c1", 4}, {"o", "", 9}}
	// order: r, c1, g, c2
	for _, c := range []struct {
		cur  string
		dir  int
		want string
	}{{"r", 1, "c1"}, {"c1", 1, "g"}, {"g", 1, "c2"}, {"c2", 1, "c2"}, {"r", -1, "r"}, {"c2", -1, "g"}, {"g", -1, "c1"}, {"o", 1, "o"}, {"zz", 1, "zz"}} {
		if got := ChildNav(n, c.cur, c.dir); got != c.want {
			t.Errorf("%s %d: %s want %s", c.cur, c.dir, got, c.want)
		}
	}
}

func TestLoginPollStep(t *testing.T) {
	cases := []struct {
		cancel bool
		st     LoginStatus
		el     int64
		want   LoginDecision
	}{
		{false, LoginPending, 0, LoginContinue},
		{false, LoginPending, LoginTimeoutMS - 1, LoginContinue},
		{false, LoginPending, LoginTimeoutMS, LoginTimeout},
		{false, LoginComplete, 5, LoginDone},
		{false, LoginFailed, 5, LoginFail},
		{true, LoginComplete, 5, LoginCancel},
	}
	for i, c := range cases {
		if got := LoginPollStep(c.cancel, c.st, c.el); got != c.want {
			t.Errorf("%d: %v", i, got)
		}
	}
}

func TestValidateAnswer(t *testing.T) {
	if ValidateAnswer(nil, "  ") != ErrAnswerRequired || ValidateAnswer([]string{"a"}, "") != nil || ValidateAnswer(nil, "x") != nil {
		t.Fatal("answer")
	}
}

func TestContextAndStrip(t *testing.T) {
	for _, c := range []struct {
		u, l int64
		p    int
		ok   bool
	}{{0, 100, 0, true}, {1, 200, 1, true}, {149, 1000, 15, true}, {5000, 100, 100, true}, {1, 0, 0, false}, {-1, 10, 0, false}} {
		if p, ok := ContextPercentOf(c.u, c.l); p != c.p || ok != c.ok {
			t.Errorf("%v: %d %v", c, p, ok)
		}
	}
	s := NewState()
	s.Models.Models = []wire.ModelEntry{{ProviderID: "p", ModelID: "m", ContextLimit: 1000}}
	s.Selection.Model = wire.ModelRef{ProviderID: "p", ModelID: "m"}
	s.Sessions["s"] = &SessionState{Status: AgentWaitingAnswer, Meta: wire.SessionInfo{TokensInput: 250}}
	if got := StatusStripOf(s, "s").String(); got != "waiting for answer · reconnecting · 25%" {
		t.Fatal(got)
	}
	s.Conn = ConnConnected
	s.Models.Models = nil
	if got := StatusStripOf(s, "s"); got.ContextText() != "--%" || got.Connection != "connected" {
		t.Fatal(got)
	}
}
