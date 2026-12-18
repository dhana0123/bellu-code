package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-agent-parity, Property 24: Length continuation fails after three in a row
//
// **Validates: Requirements 15.2**
func TestParityProperty24LengthContinuation(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(0, 5).Draw(t, "lengthFinishes")
		var turns []fake.Turn
		for i := 0; i < k; i++ {
			turns = append(turns, fake.Ended(provider.FinishLength, "part"))
		}
		turns = append(turns, fake.Ended(provider.FinishStop, "end"))
		p := fake.New(turns...)
		r, st, bus, sid := retryRunner(tt, p, nil, &fakeClock{})
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			t.Fatal(err)
		}
		_ = r.Wait(context.Background())
		msgs, err := st.Messages(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		splits := 0
		for _, m := range msgs {
			if m.Message.Synthetic && m.Message.Role == session.RoleUser {
				splits++
			}
		}
		if k >= 3 {
			if len(p.Requests()) != 3 || lastErrorKind(bus) != provider.KindOutputLimit {
				t.Fatalf("k=%d: requests %d error %q", k, len(p.Requests()), lastErrorKind(bus))
			}
			if splits != 2 {
				t.Fatalf("k=%d: split messages %d, want 2", k, splits)
			}
			return
		}
		if len(p.Requests()) != k+1 || lastErrorKind(bus) != "" || splits != k {
			t.Fatalf("k=%d: requests %d error %q splits %d", k, len(p.Requests()), lastErrorKind(bus), splits)
		}
	})
}

// Feature: bellu-agent-parity, Property 26: Wrap-up keeps tools and disables tool choice
//
// **Validates: Requirements 16.1, 16.2, 16.3**
func TestParityProperty26WrapUp(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.IntRange(1, 6).Draw(t, "steps")
		var script []fake.Turn
		for i := 0; i <= s; i++ {
			script = append(script, call(fmt.Sprintf("c%d", i)))
		}
		p := fake.New(script...)
		tools := &countTools{}
		r, st, _, sid := setup(tt, p, func(d *agent.Deps) { d.Tools = tools })
		in := ask("go")
		in.Agent.Steps = s
		if _, err := r.Submit(context.Background(), in, ""); err != nil {
			t.Fatal(err)
		}
		waitIdle(tt, r)
		reqs := p.Requests()
		if len(reqs) != s {
			t.Fatalf("requests = %d, want %d", len(reqs), s)
		}
		last := reqs[s-1]
		if last.ToolChoice != provider.ToolChoiceNone {
			t.Fatalf("last tool choice = %q", last.ToolChoice)
		}
		if tail := last.Messages[len(last.Messages)-1]; tail.Role != provider.RoleAssistant || tail.Text != agent.TextWrapUp {
			t.Fatalf("last message = %+v", tail)
		}
		if s > 1 {
			prev := reqs[s-2]
			a, _ := json.Marshal(prev.Tools)
			b, _ := json.Marshal(last.Tools)
			if string(a) != string(b) || prev.ToolChoice != provider.ToolChoiceAuto {
				t.Fatalf("tools changed in wrap-up: %s vs %s", a, b)
			}
		}
		if n := int(tools.runs.Load()); n != s-1 {
			t.Fatalf("tool runs = %d, want %d", n, s-1)
		}
		if d := storedToolPart(tt, st, sid, fmt.Sprintf("c%d", s-1)); d["status"] != "error" || d["error"] != "tools are off after the step limit" {
			t.Fatalf("wrap-up call part = %v", d)
		}
		msgs, _ := st.Messages(context.Background(), sid)
		for _, m := range msgs {
			for _, part := range m.Parts {
				if strings.Contains(string(part.Data), "step limit is reached") {
					t.Fatal("wrap-up text stored")
				}
			}
		}
	})
}
