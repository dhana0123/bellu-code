package agent_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-agent-parity, Property 35: Titles are generated at most once
//
// **Validates: Requirements 24.1, 24.2, 24.3**
func TestParityProperty35TitlesAtMostOnce(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		prompts := rapid.IntRange(1, 4).Draw(t, "prompts")
		rename := rapid.IntRange(-1, prompts-1).Draw(t, "renameBefore") // -1: never
		title := rapid.StringMatching(`[A-Za-z][A-Za-z ]{0,180}`).Draw(t, "generated")
		var titles []fake.Turn
		for i := 0; i < prompts; i++ {
			titles = append(titles, textTurn(title))
		}
		tp := fake.New(titles...)
		ti := &agent.Titler{Provider: tp}
		var replies []fake.Turn
		for i := 0; i < prompts; i++ {
			replies = append(replies, textTurn("done"))
		}
		r, st, _, sid := setup(tt, fake.New(replies...), withTitles(ti))
		ctx := context.Background()
		changes, got := 0, ""
		last := ""
		if s, _ := st.GetSession(ctx, sid); true {
			last = s.Title
		}
		for i := 0; i < prompts; i++ {
			if i == rename {
				if _, err := st.RenameSession(ctx, sid, "Mine"); err != nil {
					t.Fatal(err)
				}
				last = "Mine"
			}
			runPrompt(tt, r, prompt())
			ti.Wait()
			s, _ := st.GetSession(ctx, sid)
			if s.Title != last {
				changes++
				if utf8.RuneCountInString(s.Title) > 100 {
					t.Fatalf("title has %d characters", utf8.RuneCountInString(s.Title))
				}
				last = s.Title
				got = s.Title
			}
		}
		if changes > 1 {
			t.Fatalf("title changed %d times", changes)
		}
		if rename == 0 && (changes != 0 || len(tp.Requests()) != 0) {
			t.Fatalf("renamed session was titled (%d changes, %d requests)", changes, len(tp.Requests()))
		}
		if rename != 0 && changes == 1 && !strings.HasPrefix(title, strings.TrimSuffix(got, "...")) {
			t.Fatalf("title %q does not come from %q", got, title)
		}
		// A child session never gets a generated title.
		kid, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1", ParentID: sid})
		if err != nil {
			t.Fatal(err)
		}
		msgs, _ := st.Messages(ctx, sid)
		if ok, _ := ti.Generate(ctx, kid.ID, msgs[0].Message.ID, "hi", func() (string, error) { return "fake/m", nil }); ok {
			t.Fatal("child session titled")
		}
	})
}
