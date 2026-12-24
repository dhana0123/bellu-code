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

func textPart(text string) session.Part {
	b, _ := json.Marshal(map[string]string{"text": text})
	return session.Part{Type: session.PartText, Data: b}
}

// Feature: bellu-code-clean-rebuild, Property 20: Request contents
//
// **Validates: Requirements 9.1**
func TestProperty20RequestContents(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Agent with a random prompt and random per-tool flags.
		pool := append([]string{}, DefaultTools...)
		pool = append(pool, "srv_a", "srv_b", "srv_c")
		flags := map[string]bool{}
		for _, n := range pool {
			if rapid.Bool().Draw(t, "flagged_"+n) {
				flags[n] = rapid.Bool().Draw(t, "enabled_"+n)
			}
		}
		a := Agent{
			Name:   "x",
			Prompt: "PROMPT:" + rapid.StringN(0, 30, -1).Draw(t, "prompt"),
			Tools:  flags,
		}

		// Tools on offer: a random subset of the pool.
		var offered []provider.ToolSpec
		var want []string
		for _, n := range pool {
			if rapid.Bool().Draw(t, "offered_"+n) {
				offered = append(offered, provider.ToolSpec{Name: n})
				if v, ok := flags[n]; !ok || v {
					want = append(want, n)
				}
			}
		}

		// Instructions in render order.
		nIns := rapid.IntRange(0, 4).Draw(t, "instructions")
		var ins []InstructionFile
		for i := 0; i < nIns; i++ {
			ins = append(ins, InstructionFile{
				Path:    fmt.Sprintf("/p/%d/AGENTS.md", i),
				Content: rapid.String().Draw(t, "content"),
			})
		}

		// History: alternating user/assistant text messages, ending with the
		// new user message. Optionally one compaction.
		n := rapid.IntRange(0, 6).Draw(t, "pairs")
		var hist []session.MessageWithParts
		for i := 0; i < n; i++ {
			hist = append(hist,
				session.MessageWithParts{
					Message: session.Message{ID: fmt.Sprintf("u%d", i), Role: session.RoleUser},
					Parts:   []session.Part{textPart(fmt.Sprintf("user %d", i))},
				},
				session.MessageWithParts{
					Message: session.Message{ID: fmt.Sprintf("a%d", i), Role: session.RoleAssistant},
					Parts:   []session.Part{textPart(fmt.Sprintf("assistant %d", i))},
				})
		}
		newText := "the new message"
		hist = append(hist, session.MessageWithParts{
			Message: session.Message{ID: "new", Role: session.RoleUser},
			Parts:   []session.Part{textPart(newText)},
		})

		// wantMsgs are the expected provider messages of the history.
		through, carrier := -1, -1
		summary := ""
		if len(hist) > 1 && rapid.Bool().Draw(t, "compacted") {
			// through < carrier < last index.
			through = rapid.IntRange(0, len(hist)-2).Draw(t, "through")
			carrier = rapid.IntRange(through+1, len(hist)-1).Draw(t, "carrier")
			if carrier == len(hist)-1 {
				// Insert the carrier before the new message instead.
				c := session.MessageWithParts{Message: session.Message{ID: "carrier", Role: session.RoleAssistant}}
				hist = append(hist[:carrier], append([]session.MessageWithParts{c}, hist[carrier:]...)...)
			}
			summary = "SUMMARY-" + rapid.StringMatching(`[a-z]{1,10}`).Draw(t, "summary")
			d, _ := json.Marshal(map[string]string{"summary": summary, "through_message_id": hist[through].Message.ID})
			hist[carrier].Parts = append(hist[carrier].Parts, session.Part{Type: session.PartCompaction, Data: d})
		}

		var wantMsgs []provider.Message
		if summary != "" {
			wantMsgs = append(wantMsgs, provider.Message{
				Role: provider.RoleUser,
				Text: "Summary of the earlier conversation:\n" + summary,
			})
		}
		for i, m := range hist {
			if i <= through || i == carrier || len(m.Parts) == 0 || m.Parts[0].Type != session.PartText {
				continue
			}
			var d struct{ Text string }
			_ = json.Unmarshal(m.Parts[0].Data, &d)
			want := provider.Message{Role: provider.RoleUser, Text: d.Text, EffortSet: !m.Message.Synthetic}
			if m.Message.Role == session.RoleAssistant {
				want.Role = provider.RoleAssistant
				want.EffortSet = false
				want.Blocks = []provider.Block{{Kind: provider.BlockText, Text: d.Text}}
			}
			wantMsgs = append(wantMsgs, want)
		}

		req, err := BuildRequest(RequestInput{
			Agent:        a,
			Model:        "p/m",
			Instructions: ins,
			History:      hist,
			Tools:        offered,
		})
		if err != nil {
			t.Fatal(err)
		}

		// System prompt first, then the notes of the offered tools, then
		// all instruction files in one block.
		wantSys := []string{a.Prompt}
		if g := toolGuidance(FilterTools(a, offered)); g != "" {
			wantSys = append(wantSys, g)
		}
		if len(ins) > 0 {
			wantSys = append(wantSys, RenderInstructions(ins))
		}
		if !reflect.DeepEqual(req.System, wantSys) {
			t.Fatalf("system = %q, want %q", req.System, wantSys)
		}
		// History from the last compaction onward, new user message last.
		if !reflect.DeepEqual(req.Messages, wantMsgs) {
			t.Fatalf("messages = %+v\nwant     %+v", req.Messages, wantMsgs)
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != provider.RoleUser || last.Text != newText {
			t.Fatalf("last message = %+v", last)
		}

		// Exactly the enabled tools.
		var got []string
		for _, ts := range req.Tools {
			got = append(got, ts.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("tools = %v, want %v", got, want)
		}
	})
}
