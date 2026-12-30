package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// toolTurn is a scripted provider turn that calls one tool.
func toolTurn(id, name, args string) fake.Turn {
	return fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: id, Name: name, Arguments: []byte(args)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}
}

func textTurn(s string) fake.Turn {
	return fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: s}}}
}

// TestTUIFakeProviderIntegration drives the real TUI model against a real Core
// with a scripted provider over real HTTP and SSE: a prompt, a tool call, a
// permission request and a question (Requirement 19.4).
func TestTUIFakeProviderIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test skipped in -short mode")
	}
	core := startScriptedCore(t,
		textTurn("Hello from the fake provider"),
		toolTurn("c1", "read", `{"path":"notes.txt"}`),
		textTurn("Read step finished"),
		toolTurn("c2", "write", `{"path":"out.txt","content":"written by the fake"}`),
		textTurn("Write step finished"),
		toolTurn("c3", "question", `{"questions":[{"header":"Pick","text":"Which letter?","options":[{"label":"Alpha"},{"label":"Beta"}]}]}`),
		textTurn("Question step finished"),
	)
	if err := os.WriteFile(filepath.Join(core.Dir, "notes.txt"), []byte("alpha-line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client, err := api.New(core.URL, "u", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	model := &wire.ModelRef{ProviderID: "fake", ModelID: "m"}
	runner := &app.Runner{API: client}
	l := tuiLaunch{Client: client, Files: statefiles.NewMemory(), Theme: th, Prefs: prefs.Default()}
	reg := buildTUIRegistry(l, runner)
	h := app.NewHeadless(app.Options{
		Registry: reg, Runner: runner, Prefs: prefs.Default(), Context: ctx,
		Init: func(s *store.State) { s.Selection.Model = *model },
	}, 120, 40)

	events := app.StartStream(ctx, &api.EventStream{BaseURL: core.URL, Doer: &http.Client{}})

	frame := func() string { return strings.Join(termtest.New(h, 120, 40).Grid().Rows(), "\n") }

	// await pumps the Event_Stream into the model until the frame holds every
	// text, or the overall deadline ends; the failure names the step.
	await := func(step string, texts ...string) string {
		t.Helper()
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			f := frame()
			ok := true
			for _, s := range texts {
				if !strings.Contains(f, s) {
					ok = false
					break
				}
			}
			if ok {
				return f
			}
			select {
			case v, open := <-events:
				if !open {
					t.Fatalf("step %q did not finish: event stream closed\n%s", step, f)
				}
				h.Deliver(v)
			case <-tick.C:
			case <-ctx.Done():
				t.Fatalf("step %q did not finish within 60s; wanted %q in the frame:\n%s", step, texts, f)
			}
		}
	}
	key := func(c rune, text string) { h.Send(tea.KeyPressMsg{Code: c, Text: text}) }
	typ := func(s string) {
		for _, c := range s {
			key(c, string(c))
		}
	}

	// Setup: the stream connects, then the session opens.
	await("connect the event stream", "")
	info, err := client.CreateSession(ctx, api.CreateSession{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	h.Send(store.SessionCreated{Data: wire.SessionData{Session: info}})
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: info.ID}})

	// Step 1: a prompt.
	typ("say hello")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	await("prompt", "say hello", "Hello from the fake provider")

	// Step 2: a tool call that needs no permission.
	typ("read the notes")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	f := await("tool call", "Explored: 1 read", "Read step finished")
	if strings.Count(f, "Read step finished") != 1 || strings.Count(f, "Hello from the fake provider") != 1 {
		t.Errorf("streamed text shown more than once:\n%s", f)
	}

	// Step 3: a permission request, answered with allow once.
	typ("write a file")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	await("permission request", "Permission required", "out.txt", "Allow once")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	f = await("permission reply", "Write step finished")
	if strings.Contains(f, "Permission required") {
		t.Errorf("permission prompt still shown after the reply:\n%s", f)
	}
	if b, err := os.ReadFile(filepath.Join(core.Dir, "out.txt")); err != nil || string(b) != "written by the fake" {
		t.Errorf("out.txt = %q, %v", b, err)
	}

	// Step 4: a question, answered with the first option.
	typ("ask me")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	await("question", "Which letter?", "Alpha", "Beta")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	f = await("question answer", "Question step finished")
	if strings.Contains(f, "Which letter?") && strings.Contains(f, "Type your own answer") {
		t.Errorf("question prompt still shown after the answer:\n%s", f)
	}
}
