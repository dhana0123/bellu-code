package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"pgregory.net/rapid"
)

// builtRequest builds the provider request of the last user message of a
// session from its stored history.
func (e *env) builtRequest(t interface{ Fatalf(string, ...any) }, sid string) provider.Request {
	ctx := context.Background()
	sess, err := e.core.d.Store.GetSession(ctx, sid)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	ag, err := agent.Resolve(e.core.cfg(), sess.Agent)
	if err != nil {
		t.Fatalf("agent: %v", err)
	}
	hist, err := e.core.d.Store.Messages(ctx, sid)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	req, err := agent.BuildRequest(agent.RequestInput{Agent: ag, History: hist, Images: true})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	return req
}

// Feature: skills-mcp-context-composer-parity, Property 13: A queued prompt's
// refs reach the model unchanged on delivery.
//
// **Validates: Requirements 5.9**
func TestProperty13QueuedRefsDeliveredUnchanged(t *testing.T) {
	e := refsEnv(t)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	contents := map[string][]byte{"t": []byte("some text"), "i": png, "b": {0, 1, 2, 3}}
	sub := agent.Subagents(config.Default())[0].Name
	bodies := map[string]string{"alpha": "ALPHA BODY", "beta": "BETA BODY"}
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		kinds := rapid.SliceOfN(rapid.SampledFrom([]string{"t", "i", "b"}), 0, 4).Draw(rt, "kinds")
		var files []FileRef
		for _, k := range kinds {
			n++
			name := fmt.Sprintf("q%d.%s", n, k)
			if err := os.WriteFile(filepath.Join(e.dir, name), contents[k], 0o644); err != nil {
				rt.Fatal(err)
			}
			files = append(files, FileRef{Kind: FileRefPath, Path: name})
		}
		skills := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"alpha", "beta"}), 0, 2, func(s string) string { return s }).Draw(rt, "skills")
		var agents []string
		if rapid.Bool().Draw(rt, "agent") {
			agents = []string{sub}
		}
		req := PromptRequest{Text: "look", Skills: skills, Agents: agents, Files: files, Delivery: session.DeliveryQueue}
		dropped := rapid.Bool().Draw(rt, "dropped")

		// Direct submission.
		direct := e.newSession()
		warm := func(sid string) {
			rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(rt, PromptRequest{Text: "warm"}))
			if rec.Code != 202 {
				rt.Fatalf("warm: %d %s", rec.Code, rec.Body)
			}
			e.waitIdle(sid)
		}
		warm(direct)
		if rec := e.do("POST", "/api/session/"+direct+"/prompt", promptBody(rt, req)); rec.Code != 202 {
			rt.Fatalf("direct: %d %s", rec.Code, rec.Body)
		}
		e.waitIdle(direct)
		want := e.builtRequest(rt, direct)

		// Queued item; the in-memory input is dropped when dropped is set by
		// storing the item as another path (or a restart) would.
		other := e.newSession()
		warm(other)
		if dropped {
			var sb []agent.SkillBody
			for _, s := range skills {
				sb = append(sb, agent.SkillBody{Name: s, Body: bodies[s]})
			}
			refs, err := json.Marshal(promptRefs{Skills: skills, Agents: agents, Files: files})
			if err != nil {
				rt.Fatal(err)
			}
			if _, err := e.core.d.Store.AddInbox(context.Background(), session.InboxItem{
				SessionID: other, Kind: session.InboxPrompt, Delivery: session.DeliveryQueue,
				Text: agent.ComposePrompt("look", sb, agents), Agent: "build", Refs: refs,
			}); err != nil {
				rt.Fatal(err)
			}
			if err := e.core.runner(other).Wake(); err != nil {
				rt.Fatal(err)
			}
		} else if rec := e.do("POST", "/api/session/"+other+"/prompt", promptBody(rt, req)); rec.Code != 202 {
			rt.Fatalf("queued: %d %s", rec.Code, rec.Body)
		}
		e.waitIdle(other)
		got := e.builtRequest(rt, other)

		if !reflect.DeepEqual(got.System, want.System) || !reflect.DeepEqual(got.Messages, want.Messages) {
			rt.Fatalf("dropped=%v: built request differs\n got: %+v\nwant: %+v", dropped, got.Messages, want.Messages)
		}
	})
}
