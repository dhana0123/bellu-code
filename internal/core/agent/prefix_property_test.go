package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// Feature: bellu-agent-parity, Property 29: Stable request prefix and breakpoint budget
//
// **Validates: Requirements 18.1, 18.2, 18.3**
func TestParityProperty29StablePrefixAndMarks(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		steps := rapid.IntRange(2, 5).Draw(t, "steps")
		var script []fake.Turn
		for i := 0; i < steps-1; i++ {
			script = append(script, call(fmt.Sprintf("c%d", i)))
		}
		script = append(script, say("end"))
		p := fake.New(script...)
		files := []agent.InstructionFile{{Path: "/w/AGENTS.md", Content: "v0"}}
		changes := rapid.SliceOfN(rapid.Bool(), 16, 16).Draw(t, "changeInstructions")
		var mu sync.Mutex
		n := 0
		r, _, _, sid := setup(tt, p, func(d *agent.Deps) {
			d.Tools = &countTools{}
			d.Instructions = func() []agent.InstructionFile {
				mu.Lock()
				defer mu.Unlock()
				n++
				if changes[n%len(changes)] {
					files = []agent.InstructionFile{{Path: "/w/AGENTS.md", Content: fmt.Sprintf("v%d", n)}}
				}
				return files
			}
		})
		if _, err := r.Submit(context.Background(), ask("go"), ""); err != nil {
			t.Fatal(err)
		}
		waitIdle(tt, r)
		reqs := p.Requests()
		if len(reqs) != steps {
			t.Fatalf("requests = %d, want %d", len(reqs), steps)
		}
		for i := 1; i < len(reqs); i++ {
			a, _ := json.Marshal(reqs[i-1].System)
			b, _ := json.Marshal(reqs[i].System)
			ta, _ := json.Marshal(reqs[i-1].Tools)
			tb, _ := json.Marshal(reqs[i].Tools)
			if string(a) != string(b) || string(ta) != string(tb) {
				t.Fatalf("step %d prefix changed:\n%s\n%s", i+1, a, b)
			}
		}
		for i, req := range reqs {
			if req.Cache.CacheKey() != sid {
				t.Fatalf("step %d cache key = %q", i+1, req.Cache.CacheKey())
			}
			m := req.Cache.Marks(len(req.Tools), len(req.System), len(req.Messages))
			if m.Count() > provider.MaxCacheMarks {
				t.Fatalf("step %d has %d marks", i+1, m.Count())
			}
			if len(req.Tools) > 0 && !m.Tool {
				t.Fatalf("step %d: last tool not marked", i+1)
			}
			if !m.HasSystem(0) || !m.HasSystem(len(req.System)-1) || !m.HasMessage(len(req.Messages)-1) {
				t.Fatalf("step %d marks = %+v", i+1, m)
			}
		}
	})
}
