//go:build !windows

package shell

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestStartOutputNotify(t *testing.T) {
	var mu sync.Mutex
	var states []string
	done := make(chan struct{}, 4)
	r := New(t.TempDir(), nil, func(_ context.Context, sid, text string, n session.Notice) error {
		mu.Lock()
		states = append(states, n.State)
		mu.Unlock()
		if !strings.Contains(text, "hello") {
			t.Errorf("text lacks output: %q", text)
		}
		done <- struct{}{}
		return nil
	})
	defer r.CloseAll()
	info, err := r.Start(context.Background(), Spec{Command: "echo hello", Workdir: t.TempDir(), SessionID: "s1", Shell: "/bin/sh", Args: []string{"-c"}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no notice")
	}
	got, _ := r.Get(info.ID)
	if got.Status != StatusExited || got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("info %+v", got)
	}
	out, err := r.Output(info.ID, nil, 0)
	if err != nil || out.Output != "hello\n" || out.Cursor != 6 || out.Size != 6 {
		t.Fatalf("out %+v %v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) != 1 || states[0] != "completed" {
		t.Fatalf("states %v", states)
	}
}

func TestKillAborted(t *testing.T) {
	done := make(chan string, 2)
	r := New(t.TempDir(), nil, func(_ context.Context, _, _ string, n session.Notice) error { done <- n.State; return nil })
	defer r.CloseAll()
	info, err := r.Start(context.Background(), Spec{Command: "sleep 30", Workdir: t.TempDir(), SessionID: "s1", Shell: "/bin/sh", Args: []string{"-c"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-done:
		if s != "aborted" {
			t.Fatalf("state %s", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notice")
	}
}

func TestOutputTailAndUTF8(t *testing.T) {
	o := &outFile{}
	f, err := openTemp(t)
	if err != nil {
		t.Fatal(err)
	}
	o.f = f
	chunk := []byte(strings.Repeat("é", 1000))
	for i := 0; i < 700; i++ {
		_, _ = o.Write(chunk)
	}
	if o.length > DisplayLimit {
		t.Fatalf("file not trimmed: %d", o.length)
	}
	if o.size() != 700*2000 {
		t.Fatalf("size %d", o.size())
	}
	c := int64(0)
	page := o.read(&c, 1001)
	if !page.Truncated || !strings.HasPrefix(page.Output, "é") || len(page.Output)%2 != 0 {
		t.Fatalf("page %d trunc=%v", len(page.Output), page.Truncated)
	}
}

func TestOutputSmallLimitAdvancesAtMultibyteRune(t *testing.T) {
	f, err := openTemp(t)
	if err != nil {
		t.Fatal(err)
	}
	o := &outFile{f: f}
	_, _ = o.Write([]byte("a€😀b"))
	c := int64(0)
	var got strings.Builder
	for i := 0; i < 20; i++ {
		page := o.read(&c, 1)
		if page.Output == "" {
			break
		}
		got.WriteString(page.Output)
		c = page.Cursor
	}
	if got.String() != "a€😀b" || c != o.size() {
		t.Fatalf("paged %q cursor %d size %d", got.String(), c, o.size())
	}
}
