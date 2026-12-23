package agent

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func drawInput(t *rapid.T) RequestInput {
	pool := append([]string{}, DefaultTools...)
	pool = append(pool, "srv_a", "srv_b")
	flags := map[string]bool{}
	var offered []provider.ToolSpec
	for _, n := range pool {
		if rapid.Bool().Draw(t, "flag_"+n) {
			flags[n] = rapid.Bool().Draw(t, "en_"+n)
		}
		if rapid.Bool().Draw(t, "off_"+n) {
			offered = append(offered, provider.ToolSpec{Name: n})
		}
	}
	in := RequestInput{
		Agent:  Agent{Name: "x", Prompt: rapid.StringN(0, 20, -1).Draw(t, "prompt"), Tools: flags},
		Tools:  offered,
		Images: rapid.Bool().Draw(t, "images"),
	}
	switch rapid.IntRange(0, 2).Draw(t, "src") {
	case 0:
		in.Baseline = rapid.StringN(0, 20, -1).Draw(t, "baseline")
	case 1:
		in.Instructions = []InstructionFile{{Path: "/p/AGENTS.md", Content: rapid.StringN(0, 20, -1).Draw(t, "ins")}}
	}
	n := rapid.IntRange(0, 6).Draw(t, "n")
	for i := 0; i < n; i++ {
		role := session.RoleUser
		if rapid.Bool().Draw(t, "asst") {
			role = session.RoleAssistant
		}
		m := session.MessageWithParts{
			Message: session.Message{ID: fmt.Sprintf("m%d", i), Role: role},
			Parts:   []session.Part{textPart(rapid.StringN(0, 10, -1).Draw(t, "text"))},
		}
		in.History = append(in.History, m)
	}
	// Zero or more compaction parts at arbitrary positions.
	for i := range in.History {
		if rapid.Bool().Draw(t, "compact") {
			through := in.History[rapid.IntRange(0, len(in.History)-1).Draw(t, "through")].Message.ID
			sum := rapid.StringMatching(`[a-z]{0,6}`).Draw(t, "sum")
			d, _ := json.Marshal(map[string]string{"summary": sum, "through_message_id": through})
			in.History[i].Parts = append(in.History[i].Parts, session.Part{Type: session.PartCompaction, Data: d})
		}
	}
	in.History = append(in.History, session.MessageWithParts{
		Message: session.Message{ID: "new", Role: session.RoleUser},
		Parts:   []session.Part{textPart("go")},
	})
	return in
}

// Feature: skills-mcp-context-composer-parity, Property 24: The system route answers with exactly what a request would send
//
// **Validates: Requirements 16.1**
func TestProperty24SystemBlocksMatchRequest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := drawInput(t)
		req, err := BuildRequest(in)
		if err != nil {
			t.Fatal(err)
		}
		got := SystemBlocks(in)
		if !reflect.DeepEqual(req.System, got) {
			t.Fatalf("System %q != SystemBlocks %q", req.System, got)
		}
		for _, b := range got {
			if b == "" {
				t.Fatal("empty block")
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 25: Model messages equal the post-compaction history, summary-prefixed
//
// **Validates: Requirements 16.2**
func TestProperty25ModelMessagesMatchRequest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := drawInput(t)
		req, err := BuildRequest(in)
		if err != nil {
			t.Fatal(err)
		}
		prov, model := splitModel(in.Model)
		got := ModelMessages(in.History, in.Images, prov, model)
		if !reflect.DeepEqual(req.Messages, got) {
			t.Fatalf("Messages %+v != ModelMessages %+v", req.Messages, got)
		}
		h := FromLastCompaction(in.History)
		if h.Summary != "" && (len(got) == 0 || got[0].Text != "Summary of the earlier conversation:\n"+h.Summary) {
			t.Fatalf("summary not first: %+v", got)
		}
	})
}
