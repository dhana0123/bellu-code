package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// reloadWithin is the Requirement 6.9 and 6.10 deadline.
const reloadWithin = 2 * time.Second

type hotReloadEnv struct {
	project string
	file    string
	snap    *Snapshot
	sub     *event.Subscription
}

func startHotReload(t *testing.T, initial string) *hotReloadEnv {
	t.Helper()
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, "bellu.json")
	if initial != "" {
		if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{Project: project, Home: filepath.Join(root, "home"), Getenv: func(string) string { return "" }}
	snap, err := Startup(opts, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	sub := bus.Subscribe()
	w := NewWatcher(opts, snap, bus)
	if err := w.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close(); sub.Close() })
	return &hotReloadEnv{project: project, file: file, snap: snap, sub: sub}
}

func (e *hotReloadEnv) next(t *testing.T) event.Event {
	t.Helper()
	select {
	case ev, ok := <-e.sub.C:
		if !ok {
			t.Fatal("subscription closed")
		}
		return ev
	case <-time.After(reloadWithin):
		t.Fatalf("no event within %s", reloadWithin)
	}
	return event.Event{}
}

func (e *hotReloadEnv) expectType(t *testing.T, typ string) event.Event {
	t.Helper()
	ev := e.next(t)
	if ev.Type != typ {
		t.Fatalf("event type = %s (%s), want %s", ev.Type, ev.Data, typ)
	}
	return ev
}

func (e *hotReloadEnv) write(t *testing.T, s string) {
	t.Helper()
	if err := os.WriteFile(e.file, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHotReloadValidChangePublishesUpdated(t *testing.T) {
	e := startHotReload(t, `{"model":"anthropic/one"}`)
	if got := e.snap.Current().Config.Model; got != "anthropic/one" {
		t.Fatalf("initial model = %q", got)
	}
	start := time.Now()
	e.write(t, `{"model":"anthropic/two"}`)
	e.expectType(t, event.TypeConfigUpdated)
	if d := time.Since(start); d > reloadWithin {
		t.Fatalf("reload took %s", d)
	}
	if got := e.snap.Current().Config.Model; got != "anthropic/two" {
		t.Fatalf("model after reload = %q", got)
	}
}

func TestHotReloadInvalidChangeKeepsOldValues(t *testing.T) {
	e := startHotReload(t, `{"model":"anthropic/one"}`)
	e.write(t, `{"model": `)
	ev := e.expectType(t, event.TypeConfigInvalid)
	if len(ev.Data) == 0 || !containsSource(ev.Data, e.file) {
		t.Fatalf("config.invalid data does not name %s: %s", e.file, ev.Data)
	}
	if got := e.snap.Current().Config.Model; got != "anthropic/one" {
		t.Fatalf("model after invalid change = %q, want old value", got)
	}
	// A later valid write recovers.
	e.write(t, `{"model":"anthropic/three"}`)
	e.expectType(t, event.TypeConfigUpdated)
	if got := e.snap.Current().Config.Model; got != "anthropic/three" {
		t.Fatalf("model after recovery = %q", got)
	}
}

func TestHotReloadDeleteReloadsDefaultsAndRecreateReloads(t *testing.T) {
	e := startHotReload(t, `{"model":"anthropic/one"}`)
	if err := os.Remove(e.file); err != nil {
		t.Fatal(err)
	}
	e.expectType(t, event.TypeConfigUpdated)
	if got, want := e.snap.Current().Config.Model, Default().Model; got != want {
		t.Fatalf("model after delete = %q, want default %q", got, want)
	}
	// Keeps watching after delete: recreating the file reloads.
	e.write(t, `{"model":"anthropic/again"}`)
	e.expectType(t, event.TypeConfigUpdated)
	if got := e.snap.Current().Config.Model; got != "anthropic/again" {
		t.Fatalf("model after recreate = %q", got)
	}
}

func TestHotReloadFirstWriteCreatesFileAndProjectDotBellu(t *testing.T) {
	e := startHotReload(t, "")
	dir := filepath.Join(e.project, ".bellu")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bellu.json"), []byte(`{"model":"anthropic/dot"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The folder did not exist when watching began; events may arrive in
	// more than one batch, so wait for the update that carries the value.
	deadline := time.After(reloadWithin)
	for e.snap.Current().Config.Model != "anthropic/dot" {
		select {
		case <-e.sub.C:
		case <-deadline:
			t.Fatalf("model = %q, want anthropic/dot", e.snap.Current().Config.Model)
		}
	}
}

func containsSource(data []byte, path string) bool {
	return len(data) > 0 && indexOf(string(data), path) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
