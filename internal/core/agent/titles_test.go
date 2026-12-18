package agent_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func textTurn(s string) fake.Turn {
	return fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: s}}}
}

// withTitles wires ti into the runner of setup.
func withTitles(ti *agent.Titler) func(*agent.Deps) {
	return func(d *agent.Deps) { ti.Store = d.Store; d.Titles = ti }
}

func runPrompt(t *testing.T, r *agent.Runner, in agent.PromptInput) {
	t.Helper()
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTitleFromFirstPromptWithSmallModel(t *testing.T) {
	tp := fake.New(textTurn("\n  Fix login redirect loop  \nextra line"))
	ti := &agent.Titler{Provider: tp, Small: func(primary string) string {
		if primary != "fake/m" {
			t.Errorf("Small got %q", primary)
		}
		return "fake/small"
	}}
	r, st, bus, sid := setup(t, fake.New(textTurn("done")), withTitles(ti))
	in := prompt()
	in.Text = "the login page keeps redirecting"
	runPrompt(t, r, in)
	ti.Wait()

	s, _ := st.GetSession(context.Background(), sid)
	if s.Title != "Fix login redirect loop" || s.TitleAuto {
		t.Fatalf("session = %q auto=%v", s.Title, s.TitleAuto)
	}
	reqs := tp.Requests()
	if len(reqs) != 1 {
		t.Fatalf("title requests = %d", len(reqs))
	}
	q := reqs[0]
	if q.Model != "fake/small" || q.MaxOut != 64 || len(q.Tools) != 0 || len(q.System) != 1 ||
		len(q.Messages) != 1 || q.Messages[0].Text != in.Text {
		t.Fatalf("request = %+v", q)
	}
	if count(bus, event.TypeSessionUpdated) < 1 {
		t.Fatal("no session.updated")
	}

	// A later prompt does not title again.
	runPrompt(t, r, in)
	ti.Wait()
	if n := len(tp.Requests()); n != 1 {
		t.Fatalf("title requests after second prompt = %d", n)
	}
}

func TestTitleRetriesWithSessionModel(t *testing.T) {
	tp := fake.New(fake.Turn{Err: provider.NewError("fake", "", 500, provider.KindServer, "boom")}, textTurn("Retry title"))
	ti := &agent.Titler{Provider: tp, Small: func(string) string { return "fake/small" }}
	r, st, _, sid := setup(t, fake.New(textTurn("done")), withTitles(ti))
	runPrompt(t, r, prompt())
	ti.Wait()
	reqs := tp.Requests()
	if len(reqs) != 2 || reqs[0].Model != "fake/small" || reqs[1].Model != "fake/m" {
		t.Fatalf("requests = %+v", reqs)
	}
	if s, _ := st.GetSession(context.Background(), sid); s.Title != "Retry title" {
		t.Fatalf("title = %q", s.Title)
	}
}

func TestTitleFailureKeepsTitleAndTurn(t *testing.T) {
	for name, tp := range map[string]provider.Provider{
		"empty answer": fake.New(textTurn(" \n\n ")),
		"timeout":      blockingProvider{started: make(chan struct{})},
	} {
		t.Run(name, func(t *testing.T) {
			ti := &agent.Titler{Provider: tp, Timeout: 50 * time.Millisecond}
			r, st, _, sid := setup(t, fake.New(textTurn("done")), withTitles(ti))
			before, _ := st.GetSession(context.Background(), sid)
			runPrompt(t, r, prompt())
			ti.Wait()
			s, _ := st.GetSession(context.Background(), sid)
			if s.Title != before.Title || !s.TitleAuto {
				t.Fatalf("title changed: %q auto=%v", s.Title, s.TitleAuto)
			}
			msgs, _ := st.Messages(context.Background(), sid)
			if last := msgs[len(msgs)-1].Message; last.Outcome != "completed" {
				t.Fatalf("turn outcome = %q", last.Outcome)
			}
		})
	}
}

func TestTitleSkipsRenamedAndChildSessions(t *testing.T) {
	ctx := context.Background()
	tp := fake.New(textTurn("Generated"))
	ti := &agent.Titler{Provider: tp}
	r, st, _, sid := setup(t, fake.New(textTurn("done")), withTitles(&agent.Titler{}))
	ti.Store = st
	runPrompt(t, r, prompt())
	msgs, _ := st.Messages(ctx, sid)
	first := msgs[0].Message.ID
	primary := func() (string, error) { return "fake/m", nil }

	// A user rename makes the title non-automatic.
	if _, err := st.RenameSession(ctx, sid, "Mine"); err != nil {
		t.Fatal(err)
	}
	if ok, err := ti.Generate(ctx, sid, first, "hi", primary); ok || err != nil {
		t.Fatalf("renamed: %v %v", ok, err)
	}

	// A child session is never titled.
	kid, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1", ParentID: sid})
	if err != nil {
		t.Fatal(err)
	}
	if kid.TitleAuto {
		t.Fatal("child session has an automatic title")
	}
	if ok, err := ti.Generate(ctx, kid.ID, first, "hi", primary); ok || err != nil {
		t.Fatalf("child: %v %v", ok, err)
	}

	// A message that is not the first user message is not titled.
	top, _ := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if ok, err := ti.Generate(ctx, top.ID, "msg_other", "hi", primary); ok || err != nil {
		t.Fatalf("not first: %v %v", ok, err)
	}
	if n := len(tp.Requests()); n != 0 {
		t.Fatalf("title requests = %d", n)
	}
}

func TestCleanTitle(t *testing.T) {
	long := strings.Repeat("é", 150)
	for in, want := range map[string]string{
		"":                       "",
		" \n\t\n":                "",
		"\n\n  Hello  \nnext":    "Hello",
		long:                     strings.Repeat("é", 97) + "...",
		strings.Repeat("a", 100): strings.Repeat("a", 100),
	} {
		got := agent.CleanTitle(in)
		if got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
		if utf8.RuneCountInString(got) > 100 {
			t.Errorf("too long: %d", utf8.RuneCountInString(got))
		}
	}
}
