//go:build !windows

package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/shell"
)

type shellNotifyCall struct {
	sessionID string
	text      string
	notice    session.Notice
}

type shellNotifyRec struct {
	mu    sync.Mutex
	calls []shellNotifyCall
}

func (r *shellNotifyRec) snapshot() []shellNotifyCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]shellNotifyCall(nil), r.calls...)
}

// shellNotifyEnv wires a real Core and store to a shell registry whose
// notifier records each call and then forwards to Core.Notify.
func shellNotifyEnv(t *testing.T) (*env, *shell.Registry, *shellNotifyRec) {
	t.Helper()
	e := newEnv(t)
	rec := &shellNotifyRec{}
	reg := shell.New(t.TempDir(), e.bus, nil)
	t.Cleanup(reg.CloseAll)
	reg.SetNotifier(func(ctx context.Context, id, text string, n session.Notice) error {
		rec.mu.Lock()
		rec.calls = append(rec.calls, shellNotifyCall{id, text, n})
		rec.mu.Unlock()
		return e.core.Notify(ctx, id, text, n)
	})
	e.core.d.Shells = reg
	return e, reg, rec
}

func shellNotifySession(t *testing.T, e *env) string {
	t.Helper()
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	return s.ID
}

func shellNotifyStart(t *testing.T, e *env, reg *shell.Registry, sid, cmd string) shell.Info {
	t.Helper()
	info, err := reg.Start(context.Background(), shell.Spec{
		Command: cmd, Workdir: e.dir, SessionID: sid, Shell: "/bin/sh", Args: []string{"-c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func shellNotifyWaitCalls(t *testing.T, rec *shellNotifyRec, n int) []shellNotifyCall {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c := rec.snapshot(); len(c) >= n {
			return c
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("notifier calls = %d, want %d", len(rec.snapshot()), n)
	return nil
}

// shellNotifyInboxItems returns the shell inbox.added items of a session.
func shellNotifyInboxItems(t *testing.T, e *env, sid string) []session.InboxItem {
	t.Helper()
	var out []session.InboxItem
	for _, ev := range e.bus.Snapshot() {
		if ev.Type != "inbox.added" {
			continue
		}
		var d struct {
			Item session.InboxItem `json:"item"`
		}
		if err := json.Unmarshal(ev.Data, &d); err != nil {
			continue
		}
		it := d.Item
		if it.SessionID == sid && it.Notice != nil && it.Notice.Source == "shell" {
			out = append(out, it)
		}
	}
	return out
}

func shellNotifyIdle(t *testing.T, e *env, sid string) {
	t.Helper()
	if rn, ok := e.core.existingRunner(sid); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rn.Wait(ctx)
	}
}

func shellNotifyGone(pid int) bool {
	for i := 0; i < 100; i++ {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func TestShellNotifyExitProducesOneCompletedItem(t *testing.T) {
	e, reg, rec := shellNotifyEnv(t)
	sid := shellNotifySession(t, e)
	info := shellNotifyStart(t, e, reg, sid, "echo hello-shell")
	calls := shellNotifyWaitCalls(t, rec, 1)
	shellNotifyIdle(t, e, sid)
	time.Sleep(200 * time.Millisecond)
	if calls = rec.snapshot(); len(calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(calls))
	}
	c := calls[0]
	if c.sessionID != sid || c.notice.Source != "shell" || c.notice.State != session.OutcomeCompleted {
		t.Fatalf("call = %+v", c)
	}
	for _, want := range []string{"echo hello-shell", info.ID, "hello-shell", "0"} {
		if !strings.Contains(c.text, want) {
			t.Fatalf("text %q lacks %q", c.text, want)
		}
	}
	items := shellNotifyInboxItems(t, e, sid)
	if len(items) != 1 || !items[0].Synthetic || items[0].Notice.State != session.OutcomeCompleted {
		t.Fatalf("inbox items = %+v", items)
	}
	// The item became the synthetic user message carrying the notice.
	msgs, err := e.core.d.Store.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for _, m := range msgs {
		if m.Message.Synthetic && m.Message.Notice != nil && m.Message.Notice.Source == "shell" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("synthetic shell messages = %d, want 1", n)
	}
}

func TestShellNotifyKillProducesAbortedItem(t *testing.T) {
	e, reg, rec := shellNotifyEnv(t)
	sid := shellNotifySession(t, e)
	info := shellNotifyStart(t, e, reg, sid, "sleep 30")
	if err := reg.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	calls := shellNotifyWaitCalls(t, rec, 1)
	shellNotifyIdle(t, e, sid)
	time.Sleep(200 * time.Millisecond)
	if calls = rec.snapshot(); len(calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(calls))
	}
	if calls[0].notice.Source != "shell" || calls[0].notice.State != session.OutcomeAborted {
		t.Fatalf("notice = %+v", calls[0].notice)
	}
	items := shellNotifyInboxItems(t, e, sid)
	if len(items) != 1 || items[0].Notice.State != session.OutcomeAborted {
		t.Fatalf("inbox items = %+v", items)
	}
}

func TestShellNotifyDeleteRouteKillsAndSendsNothing(t *testing.T) {
	e, reg, rec := shellNotifyEnv(t)
	sid := shellNotifySession(t, e)
	info := shellNotifyStart(t, e, reg, sid, "sleep 30")
	if rc := e.do("DELETE", "/api/session/"+sid, ""); rc.Code != 204 {
		t.Fatalf("delete: %d", rc.Code)
	}
	if !shellNotifyGone(info.PID) {
		t.Fatal("process still alive after session delete")
	}
	time.Sleep(300 * time.Millisecond)
	if calls := rec.snapshot(); len(calls) != 0 {
		t.Fatalf("notifier called: %+v", calls)
	}
	if got := reg.List(sid); len(got) != 0 {
		t.Fatalf("shells left: %+v", got)
	}
}

func TestShellNotifyDeletedEventKillsAndSendsNothing(t *testing.T) {
	e, reg, rec := shellNotifyEnv(t)
	// The registry above was built with the Core bus; the session is removed
	// through the store so only the bus event reaches the registry.
	sid := shellNotifySession(t, e)
	info := shellNotifyStart(t, e, reg, sid, "sleep 30")
	if err := e.core.d.Store.DeleteSession(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	if !shellNotifyGone(info.PID) {
		t.Fatal("process still alive after session.deleted event")
	}
	time.Sleep(300 * time.Millisecond)
	if calls := rec.snapshot(); len(calls) != 0 {
		t.Fatalf("notifier called: %+v", calls)
	}
}
