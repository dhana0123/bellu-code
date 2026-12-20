package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestWithParentWatchIgnoresMissingOrBadValue(t *testing.T) {
	ctx := context.Background()
	for _, v := range []string{"", "abc", "0", "-3"} {
		got := withParentWatch(ctx, func(string) string { return v })
		if got != ctx {
			t.Fatalf("value %q: context was wrapped", v)
		}
	}
}

func TestWatchParentCancelsWhenParentGone(t *testing.T) {
	var gone atomic.Bool
	ctx := watchParent(context.Background(), 42, 5*time.Millisecond, func(int) bool { return !gone.Load() })
	select {
	case <-ctx.Done():
		t.Fatal("cancelled while the parent is alive")
	case <-time.After(30 * time.Millisecond):
	}
	gone.Store(true)
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("not cancelled after the parent is gone")
	}
}

func TestProcessAlive(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Fatal("own process reported as gone")
	}
	if runtime.GOOS == "windows" {
		t.Skip("child exit check uses a unix shell")
	}
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skip("no true command")
	}
	if processAlive(cmd.Process.Pid) {
		t.Fatal("exited and reaped child reported as alive")
	}
}
