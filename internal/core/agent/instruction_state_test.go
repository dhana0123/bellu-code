package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// The first step stores the instruction baseline; later steps send it
// unchanged and a change arrives once as a synthetic update in the history.
func TestInstructionBaselineAndUpdates(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("1"), say("2"), say("3"))
	day := time.Date(2025, 3, 4, 10, 0, 0, 0, time.UTC)
	first := []agent.InstructionFile{{Path: "/w/AGENTS.md", Content: "use tabs"}, {Path: "/w/old.md", Content: "old"}}
	files := first
	r, st, _, sid := setup(t, p, func(d *agent.Deps) {
		d.Instructions = func() []agent.InstructionFile { return files }
		d.Now = func() time.Time { return day }
	})
	turn := func(text string) {
		t.Helper()
		if _, err := r.Submit(ctx, ask(text), ""); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, r)
	}
	turn("a")
	files = []agent.InstructionFile{{Path: "/w/AGENTS.md", Content: "use spaces"}}
	day = day.AddDate(0, 0, 1)
	turn("b")
	turn("c") // nothing changed

	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d", len(reqs))
	}
	want := agent.RenderEntries(agent.InstructionEntries(first, nil, time.Date(2025, 3, 4, 0, 0, 0, 0, time.UTC)))
	for i, req := range reqs {
		if sys := req.System; len(sys) == 0 || sys[len(sys)-1] != want {
			t.Fatalf("request %d system = %q, want last %q", i, sys, want)
		}
	}
	var updates []string
	msgs, _ := st.Messages(ctx, sid)
	for _, m := range msgs {
		if m.Message.Synthetic {
			var d struct{ Text string }
			_ = json.Unmarshal(m.Parts[0].Data, &d)
			updates = append(updates, d.Text)
		}
	}
	if len(updates) != 1 {
		t.Fatalf("updates = %q", updates)
	}
	for _, s := range []string{"use spaces", "Wednesday, March 5, 2025", "/w/old.md are gone"} {
		if !strings.Contains(updates[0], s) {
			t.Errorf("update lacks %q: %s", s, updates[0])
		}
	}
	if strings.Contains(updates[0], "use tabs") {
		t.Errorf("update repeats the old value: %s", updates[0])
	}
	// The update is read at the step start, after the prompt, so it is the
	// last user message of the second request.
	got := userTexts(reqs[1])
	if len(got) < 2 || got[len(got)-1] != updates[0] {
		t.Fatalf("second request user texts = %q", got)
	}
}
