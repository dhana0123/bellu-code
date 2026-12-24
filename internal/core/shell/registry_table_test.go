//go:build !windows

package shell

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type notice struct {
	sid, text string
	n         session.Notice
}

type recorder struct {
	mu   sync.Mutex
	list []notice
	err  error
}

func (c *recorder) notify(_ context.Context, sid, text string, n session.Notice) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.list = append(c.list, notice{sid, text, n})
	return c.err
}

func (c *recorder) all() []notice {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]notice(nil), c.list...)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func sh(cmd, sid string) Spec {
	return Spec{Command: cmd, Workdir: "", SessionID: sid, Shell: "/bin/sh", Args: []string{"-c"}}
}

func waitStatus(t *testing.T, r *Registry, id string) Info {
	t.Helper()
	eventually(t, "shell "+id+" to stop", func() bool {
		i, err := r.Get(id)
		return err == nil && i.Status != StatusRunning
	})
	i, _ := r.Get(id)
	return i
}

func TestStartRecordsInfo(t *testing.T) {
	r := New(t.TempDir(), nil, nil)
	defer r.CloseAll()
	wd := t.TempDir()
	spec := sh("sleep 30", "s1")
	spec.Workdir = wd
	info, err := r.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(info.ID, "shl_") || info.PID <= 0 || info.Command != "sleep 30" ||
		info.Workdir != wd || info.SessionID != "s1" || info.Status != StatusRunning ||
		info.Started.IsZero() || info.Ended != nil || info.ExitCode != nil {
		t.Fatalf("info %+v", info)
	}
	if _, err := os.Stat(info.OutputFile); err != nil {
		t.Fatalf("output file: %v", err)
	}
}

func TestStartFailsWhenOutputFileCannotBeCreated(t *testing.T) {
	dir := t.TempDir()
	r := New(filepath.Join(dir, "missing", "parent"), nil, nil)
	defer r.CloseAll()
	if _, err := r.Start(context.Background(), sh("echo hi", "s1")); err == nil {
		t.Fatal("want error")
	}
	if len(r.List("")) != 0 {
		t.Fatal("shell registered despite error")
	}
}

func TestExitCodesAndOutputFile(t *testing.T) {
	cases := []struct {
		name, cmd, state string
		code             int
		status           Status
	}{
		{"zero", "echo out; echo err >&2", session.OutcomeCompleted, 0, StatusExited},
		{"nonzero", "echo bad; exit 3", session.OutcomeFailed, 3, StatusExited},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := &recorder{}
			r := New(t.TempDir(), nil, rec.notify)
			defer r.CloseAll()
			info, err := r.Start(context.Background(), sh(c.cmd, "s1"))
			if err != nil {
				t.Fatal(err)
			}
			got := waitStatus(t, r, info.ID)
			if got.Status != c.status || got.ExitCode == nil || *got.ExitCode != c.code || got.Ended == nil {
				t.Fatalf("info %+v", got)
			}
			eventually(t, "notice", func() bool { return len(rec.all()) > 0 })
			b, err := os.ReadFile(info.OutputFile)
			if err != nil {
				t.Fatal(err)
			}
			if c.name == "zero" && string(b) != "out\nerr\n" {
				t.Fatalf("file %q", b)
			}
			if c.name == "nonzero" && string(b) != "bad\n" {
				t.Fatalf("file %q", b)
			}
			out, _ := r.Output(info.ID, nil, 0)
			if out.Output != string(b) || out.Cursor != int64(len(b)) || out.Size != int64(len(b)) || out.Truncated {
				t.Fatalf("out %+v", out)
			}
			ns := rec.all()
			if len(ns) != 1 || ns[0].n.State != c.state || ns[0].n.Source != "shell" || ns[0].sid != "s1" ||
				ns[0].n.SessionID != "s1" {
				t.Fatalf("notices %+v", ns)
			}
			for _, w := range []string{info.ID, c.cmd, "Exit code: " + string(rune('0'+c.code)), strings.TrimSpace(string(b))} {
				if !strings.Contains(ns[0].text, w) {
					t.Fatalf("text lacks %q: %q", w, ns[0].text)
				}
			}
		})
	}
}

func TestKillTerminatesAndNotifiesOnce(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	info, err := r.Start(context.Background(), sh("sleep 30", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	got := waitStatus(t, r, info.ID)
	if got.Status != StatusKilled {
		t.Fatalf("status %s", got.Status)
	}
	eventually(t, "notice", func() bool { return len(rec.all()) > 0 })
	if err := r.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	ns := rec.all()
	if len(ns) != 1 || ns[0].n.State != session.OutcomeAborted {
		t.Fatalf("notices %+v", ns)
	}
	if err := r.Kill("shl_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
}

func TestKillEscalatesToSIGKILLAfterGrace(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	info, err := r.Start(context.Background(), sh("trap '' TERM; echo ready; while :; do sleep 1; done", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "trap installed", func() bool {
		o, _ := r.Output(info.ID, nil, 0)
		return strings.Contains(o.Output, "ready")
	})
	start := time.Now()
	if err := r.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(KillGrace / 3)
	if i, _ := r.Get(info.ID); i.Status != StatusRunning {
		t.Fatalf("SIGTERM alone must not stop the shell, status %s", i.Status)
	}
	got := waitStatus(t, r, info.ID)
	if el := time.Since(start); el < KillGrace-100*time.Millisecond {
		t.Fatalf("stopped after %v, before the grace period", el)
	}
	if got.Status != StatusKilled || got.ExitCode == nil || *got.ExitCode != -1 {
		t.Fatalf("info %+v", got)
	}
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	if s := rec.all()[0].n.State; s != session.OutcomeAborted {
		t.Fatalf("state %s", s)
	}
}

func TestKillExitedShellChangesNothing(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	info, _ := r.Start(context.Background(), sh("exit 2", "s1"))
	before := waitStatus(t, r, info.ID)
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	if err := r.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := r.Get(info.ID)
	if after.Status != StatusExited || *after.ExitCode != 2 || !after.Ended.Equal(*before.Ended) {
		t.Fatalf("changed: %+v -> %+v", before, after)
	}
	time.Sleep(50 * time.Millisecond)
	if len(rec.all()) != 1 {
		t.Fatalf("notices %d", len(rec.all()))
	}
}

func TestKillSessionRemovesWithoutNotice(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	var a, b, c Info
	var err error
	if a, err = r.Start(context.Background(), sh("sleep 30", "s1")); err != nil {
		t.Fatal(err)
	}
	if b, err = r.Start(context.Background(), sh("true", "s1")); err != nil {
		t.Fatal(err)
	}
	if c, err = r.Start(context.Background(), sh("sleep 30", "s2")); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, r, b.ID)
	eventually(t, "notice for the exited shell", func() bool { return len(rec.all()) == 1 })
	r.KillSession("s1")
	if got := r.List("s1"); len(got) != 0 {
		t.Fatalf("s1 left: %+v", got)
	}
	if _, err := r.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
	for _, f := range []string{a.OutputFile, b.OutputFile} {
		f := f
		eventually(t, "file removal", func() bool { _, err := os.Stat(f); return os.IsNotExist(err) })
	}
	if i, err := r.Get(c.ID); err != nil || i.Status != StatusRunning {
		t.Fatalf("s2 shell affected: %+v %v", i, err)
	}
	if _, err := os.Stat(c.OutputFile); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(rec.all()); n != 1 { // only the earlier natural exit of b
		t.Fatalf("notices %d", n)
	}
}

func TestCloseAllRemovesFilesWithoutNotice(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	run, _ := r.Start(context.Background(), sh("sleep 30", "s1"))
	done, _ := r.Start(context.Background(), sh("true", "s2"))
	waitStatus(t, r, done.ID)
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	dir := filepath.Dir(run.OutputFile)
	r.CloseAll()
	for _, f := range []string{run.OutputFile, done.OutputFile, dir} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s still exists (%v)", f, err)
		}
	}
	if len(r.List("")) != 0 {
		t.Fatal("entries left")
	}
	if n := len(rec.all()); n != 1 {
		t.Fatalf("notices %d", n)
	}
	if _, err := r.Start(context.Background(), sh("true", "s1")); err == nil {
		t.Fatal("start after close must fail")
	}
	r.CloseAll() // idempotent
}

// fakeClock is a settable clock that is safe to read from the registry goroutines.
type fakeClock struct{ ns atomic.Int64 }

func (c *fakeClock) now() time.Time          { return time.Unix(0, c.ns.Load()) }
func (c *fakeClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

func TestRetentionTTL(t *testing.T) {
	clk := &fakeClock{}
	clk.ns.Store(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	r := New(t.TempDir(), nil, nil)
	r.now = clk.now
	defer r.CloseAll()
	info, _ := r.Start(context.Background(), sh("true", "s1"))
	run, _ := r.Start(context.Background(), sh("sleep 30", "s1"))
	waitStatus(t, r, info.ID)
	clk.advance(ExitedTTL - time.Minute)
	r.sweep()
	if _, err := r.Get(info.ID); err != nil {
		t.Fatalf("removed too early: %v", err)
	}
	clk.advance(2 * time.Minute)
	r.sweep()
	if _, err := r.Get(info.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(info.OutputFile); !os.IsNotExist(err) {
		t.Fatalf("file kept: %v", err)
	}
	if i, err := r.Get(run.ID); err != nil || i.Status != StatusRunning {
		t.Fatalf("running shell swept: %+v %v", i, err)
	}
}

func TestRetentionKeepsFiftyExitedPerSession(t *testing.T) {
	clk := &fakeClock{}
	r := New(t.TempDir(), nil, nil)
	r.now = func() time.Time { clk.advance(time.Second); return clk.now() }
	defer r.CloseAll()
	var ids []string
	for i := 0; i < ExitedPerSession+5; i++ {
		info, err := r.Start(context.Background(), sh("true", "s1"))
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, r, info.ID)
		ids = append(ids, info.ID)
	}
	other, _ := r.Start(context.Background(), sh("true", "s2"))
	waitStatus(t, r, other.ID)
	// The newest shell was not counted when it started, so up to 51 exited remain.
	got := r.List("s1")
	if len(got) != ExitedPerSession+1 {
		t.Fatalf("kept %d", len(got))
	}
	if got[len(got)-1].ID != ids[len(ids)-1] || got[0].ID != ids[len(ids)-1-ExitedPerSession] {
		t.Fatalf("kept the wrong shells: first %s last %s", got[0].ID, got[len(got)-1].ID)
	}
	if _, err := r.Get(other.ID); err != nil {
		t.Fatalf("other session affected: %v", err)
	}
}

func TestEventsPublished(t *testing.T) {
	bus := event.New()
	rec := &recorder{}
	r := New(t.TempDir(), bus, rec.notify)
	defer r.CloseAll()
	info, err := r.Start(context.Background(), sh("exit 4", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, r, info.ID)
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	var types []string
	var last map[string]any
	for _, ev := range bus.Snapshot() {
		var d map[string]any
		if json.Unmarshal(ev.Data, &d) != nil || d["id"] != info.ID {
			continue
		}
		types = append(types, ev.Type)
		last = d
	}
	if len(types) != 2 || types[0] != event.TypeShellStarted || types[1] != event.TypeShellExited {
		t.Fatalf("types %v", types)
	}
	if last["session_id"] != "s1" || last["status"] != "exited" || last["exit_code"] != float64(4) {
		t.Fatalf("exit event %v", last)
	}
	if _, ok := last["output_file"]; ok {
		t.Fatal("event leaks output_file")
	}
}

func TestNotifierErrorKeepsRecord(t *testing.T) {
	rec := &recorder{err: errors.New("inbox down")}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	info, _ := r.Start(context.Background(), sh("echo x", "s1"))
	waitStatus(t, r, info.ID)
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	if _, err := r.Get(info.ID); err != nil {
		t.Fatalf("record lost: %v", err)
	}
}

func TestTimeoutNotifiesAborted(t *testing.T) {
	rec := &recorder{}
	r := New(t.TempDir(), nil, rec.notify)
	defer r.CloseAll()
	spec := sh("sleep 30", "s1")
	spec.Timeout = 100 * time.Millisecond
	info, _ := r.Start(context.Background(), spec)
	if got := waitStatus(t, r, info.ID); got.Status != StatusKilled {
		t.Fatalf("status %s", got.Status)
	}
	eventually(t, "notice", func() bool { return len(rec.all()) == 1 })
	if s := rec.all()[0].n.State; s != session.OutcomeAborted {
		t.Fatalf("state %s", s)
	}
}

// Feature: timeline-opencode-followups, Property 8: Notify at most once
// **Validates: Requirements 5.1, 5.2, 5.3, 5.6**
func TestPropertyNotifyAtMostOnce(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		ops := rapid.SliceOfN(rapid.SampledFrom([]string{"exit", "kill", "session", "closeall"}), 1, 6).Draw(rt, "ops")
		rec := &recorder{}
		r := New(t.TempDir(), nil, rec.notify)
		defer r.CloseAll()

		// An already-finished process stands in for the caller's command; the
		// test drives the result through Done.
		cmd := exec.Command("true")
		if err := cmd.Start(); err != nil {
			rt.Fatal(err)
		}
		_ = cmd.Wait()
		done := make(chan error, 1)
		var once sync.Once
		fire := func(err error) { once.Do(func() { done <- err }) }
		spec := Spec{Command: "x", SessionID: "s1", Done: done, Stop: func() { fire(errors.New("stopped")) }}
		info, err := r.Adopt(spec, cmd, nil)
		if err != nil {
			rt.Fatal(err)
		}
		cleanupFirst := ops[0] == "session" || ops[0] == "closeall"
		anyCleanup := false
		for _, op := range ops {
			switch op {
			case "exit":
				fire(nil)
			case "kill":
				_ = r.Kill(info.ID)
			case "session":
				r.KillSession("s1")
			case "closeall":
				r.CloseAll()
			}
			if op == "session" || op == "closeall" {
				anyCleanup = true
			}
		}
		fire(nil) // make sure the shell ends
		r.wg.Wait()
		n := len(rec.all())
		if n > 1 {
			rt.Fatalf("ops %v: %d notices", ops, n)
		}
		if cleanupFirst && n != 0 {
			rt.Fatalf("ops %v: cleanup first but %d notices", ops, n)
		}
		if !anyCleanup && n != 1 {
			rt.Fatalf("ops %v: want 1 notice, got %d", ops, n)
		}
	})
}
