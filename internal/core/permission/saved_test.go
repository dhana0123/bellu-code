package permission

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
)

func TestSplitCommandsAndPrefixes(t *testing.T) {
	got := SplitCommands(`git status -s && npm run build | tee "a;b" ; FOO=1 go test ./...`)
	want := []string{"git status -s", "npm run build", `tee "a;b"`, "FOO=1 go test ./..."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("split = %q", got)
	}
	for in, want := range map[string]string{
		"git status -s":       "git status",
		"git remote add o u":  "git remote add",
		"npm run build":       "npm run build",
		"ls -la":              "ls",
		"FOO=1 go test ./...": "go test",
		"git":                 "git",
	} {
		if got := CommandPrefix(in); got != want {
			t.Errorf("prefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSavePatterns(t *testing.T) {
	if got := savePatterns(Check{Tool: "read", Target: "a.go"}); !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("read = %q", got)
	}
	if got := savePatterns(Check{Tool: "shell", Command: true, Target: "git status -s && git status"}); !reflect.DeepEqual(got, []string{"git status *"}) {
		t.Fatalf("shell = %q", got)
	}
	if got := savePatterns(Check{Tool: "read", Target: "/etc/hosts", Outside: true}); !reflect.DeepEqual(got, []string{"/etc/hosts"}) {
		t.Fatalf("outside = %q", got)
	}
	if got := savePatterns(Check{Tool: "subagent", Target: "explore", Save: []string{"explore"}}); !reflect.DeepEqual(got, []string{"explore"}) {
		t.Fatalf("explicit = %q", got)
	}
}

// pendingCheck starts c and waits until its request is pending.
func pendingCheck(t *testing.T, m *Manager, c Check) (chan Verdict, Request) {
	t.Helper()
	before := len(m.List(""))
	ch := make(chan Verdict, 1)
	go func() { ch <- m.CheckVerdict(context.Background(), c) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(m.List("")) == before {
		if time.Now().After(deadline) {
			t.Fatal("no pending request")
		}
		time.Sleep(time.Millisecond)
	}
	all := m.List("")
	return ch, all[len(all)-1]
}

func TestShellApprovalCoversPrefixOnly(t *testing.T) {
	m := New(nil, nil)
	ch, req := pendingCheck(t, m, Check{SessionID: "s", ProjectID: "p", Tool: "shell", Command: true, Target: "git status -s"})
	if err := m.Reply(req.ID, ReplyAllowAlways); err != nil {
		t.Fatal(err)
	}
	if v := <-ch; v.Decision != Allowed {
		t.Fatalf("verdict = %+v", v)
	}
	ok := Check{SessionID: "s", ProjectID: "p", Tool: "shell", Command: true, Target: "git status"}
	if d := m.Check(context.Background(), ok); d != Allowed {
		t.Fatalf("git status: %v", d)
	}
	// A line mixing an approved and an unapproved command still asks.
	ch, req = pendingCheck(t, m, Check{SessionID: "s", ProjectID: "p", Tool: "shell", Command: true, Target: "git status && git push"})
	_ = m.Reply(req.ID, ReplyReject)
	if v := <-ch; v.Decision != Rejected {
		t.Fatalf("mixed line: %+v", v)
	}
}

func TestRejectCascadesWithinSessionWithFeedback(t *testing.T) {
	bus := event.New()
	m := New(bus, nil)
	a, ra := pendingCheck(t, m, Check{SessionID: "s1", ProjectID: "p", Tool: "write", Target: "a"})
	b, _ := pendingCheck(t, m, Check{SessionID: "s1", ProjectID: "p", Tool: "edit", Target: "b"})
	c, rc := pendingCheck(t, m, Check{SessionID: "s2", ProjectID: "p", Tool: "write", Target: "c"})
	if err := m.ReplyWith(ra.ID, ReplyInput{Value: ReplyReject, Feedback: "use a branch"}); err != nil {
		t.Fatal(err)
	}
	for _, ch := range []chan Verdict{a, b} {
		if v := <-ch; v.Decision != Rejected || v.Feedback != "use a branch" {
			t.Fatalf("verdict = %+v", v)
		}
	}
	if got := m.List(""); len(got) != 1 || got[0].ID != rc.ID {
		t.Fatalf("other session must stay pending: %+v", got)
	}
	_ = m.Reply(rc.ID, ReplyAllowOnce)
	<-c
}

func TestAllowAlwaysCascadesToMatchingRequests(t *testing.T) {
	m := New(nil, config.Permissions{"*": {Action: config.ActionAsk}})
	a, ra := pendingCheck(t, m, Check{SessionID: "s1", ProjectID: "p", Tool: "write", Target: "a"})
	b, _ := pendingCheck(t, m, Check{SessionID: "s2", ProjectID: "p", Tool: "write", Target: "b"})
	other, ro := pendingCheck(t, m, Check{SessionID: "s1", ProjectID: "p", Tool: "edit", Target: "x"})
	elsewhere, re := pendingCheck(t, m, Check{SessionID: "s3", ProjectID: "q", Tool: "write", Target: "a"})
	if err := m.Reply(ra.ID, ReplyAllowAlways); err != nil {
		t.Fatal(err)
	}
	for _, ch := range []chan Verdict{a, b} {
		if v := <-ch; v.Decision != Allowed {
			t.Fatalf("verdict = %+v", v)
		}
	}
	left := m.List("")
	if len(left) != 2 || left[0].ID != ro.ID || left[1].ID != re.ID {
		t.Fatalf("pending = %+v", left)
	}
	_ = m.Reply(ro.ID, ReplyAllowOnce)
	_ = m.Reply(re.ID, ReplyAllowOnce)
	<-other
	<-elsewhere
	if got := m.Remembered("p", "write"); !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("remembered = %q", got)
	}
}

func TestRulesEditAndRevoke(t *testing.T) {
	m := New(nil, nil)
	ch, req := pendingCheck(t, m, Check{SessionID: "s", ProjectID: "p", Tool: "write", Target: "a"})
	_ = m.Reply(req.ID, ReplyAllowAlways)
	<-ch
	rules, err := m.Rules("p")
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules = %+v %v", rules, err)
	}
	pat := "src/*"
	r, err := m.EditRule(rules[0].ID, nil, &pat)
	if err != nil || r.Pattern != pat {
		t.Fatalf("edit = %+v %v", r, err)
	}
	if err := m.Revoke(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Revoke(r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second revoke err = %v", err)
	}
	ch, req = pendingCheck(t, m, Check{SessionID: "s", ProjectID: "p", Tool: "write", Target: "a"})
	_ = m.Reply(req.ID, ReplyReject)
	<-ch
}

func TestFeedbackOnlyWithReject(t *testing.T) {
	m := New(nil, nil)
	ch, req := pendingCheck(t, m, Check{SessionID: "s", ProjectID: "p", Tool: "write", Target: "a"})
	if err := m.ReplyWith(req.ID, ReplyInput{Value: ReplyAllowOnce, Feedback: "x"}); !errors.Is(err, ErrBadValue) {
		t.Fatalf("err = %v", err)
	}
	_ = m.Reply(req.ID, ReplyAllowOnce)
	<-ch
}
