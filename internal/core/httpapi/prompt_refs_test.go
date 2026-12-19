package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"pgregory.net/rapid"
)

// refsEnv is a test env with two enabled skills and an upload folder.
func refsEnv(t *testing.T) *env {
	e := newEnv(t)
	e.core.d.Skills = func() skill.Result {
		return skill.Result{Skills: []skill.Info{
			{Name: "alpha", Description: "a", Content: "ALPHA BODY"},
			{Name: "beta", Description: "b", Content: "BETA BODY"},
		}}
	}
	e.core.d.UploadDir = filepath.Join(e.dir, "uploads")
	return e
}

func (e *env) newSession() string {
	e.t.Helper()
	return decode[SessionInfo](e.t, e.do("POST", "/api/session", `{}`)).ID
}

// promptBody is the JSON of a prompt request with the fake model.
func promptBody(t interface{ Fatal(...any) }, req PromptRequest) string {
	req.Model = &session.ModelRef{ProviderID: "fake", ModelID: "m"}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// waitIdle waits for the turn of a session to end.
func (e *env) waitIdle(id string) {
	e.t.Helper()
	rn, found := e.core.existingRunner(id)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = rn.Wait(ctx)
}

// storedNothing fails unless the session has no message and no pending item.
func (e *env) storedNothing(t interface{ Fatalf(string, ...any) }, id string) {
	ctx := context.Background()
	msgs, err := e.core.d.Store.Messages(ctx, id)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("messages = %d (%v), want none", len(msgs), err)
	}
	items, err := e.core.d.Store.PendingInbox(ctx, id)
	if err != nil || len(items) != 0 {
		t.Fatalf("pending inbox = %d (%v), want none", len(items), err)
	}
}

// userParts returns the parts of message msgID of the session.
func (e *env) userParts(t interface{ Fatalf(string, ...any) }, sid, msgID string) []session.Part {
	msgs, err := e.core.d.Store.Messages(context.Background(), sid)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	for _, m := range msgs {
		if m.Message.ID == msgID {
			return m.Parts
		}
	}
	t.Fatalf("message %s not found", msgID)
	return nil
}

func TestPlainPromptUnchanged(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	rec := e.do("POST", "/api/session/"+sid+"/prompt", `{"text":"  hi  ","model":{"provider_id":"fake","model_id":"m"}}`)
	if rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	acc := decode[PromptAccepted](t, rec)
	if acc.InboxID == "" || acc.MessageID == "" || acc.TurnID == "" {
		t.Fatalf("accepted = %+v", acc)
	}
	e.waitIdle(sid)
	parts := e.userParts(t, sid, acc.MessageID)
	if len(parts) != 1 || parts[0].Type != session.PartText || string(parts[0].Data) != `{"text":"hi"}` {
		t.Fatalf("parts = %+v", parts)
	}
	it, err := e.core.d.Store.GetInbox(context.Background(), acc.InboxID)
	if err != nil || len(it.Refs) != 0 || it.Text != "hi" {
		t.Fatalf("inbox item = %+v (%v)", it, err)
	}
	if rec := e.do("POST", "/api/session/"+sid+"/prompt", `{"text":"   "}`); rec.Code != 400 {
		t.Fatalf("blank text: %d", rec.Code)
	}
}

func TestPromptRefsComposeAndStore(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	if err := os.WriteFile(filepath.Join(e.dir, "a.txt"), []byte("file text"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := agent.Subagents(config.Default())[0].Name
	rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(t, PromptRequest{Text: "go",
		Skills: []string{"beta"}, Agents: []string{sub}, Files: []FileRef{{Kind: FileRefPath, Path: "a.txt"}}}))
	if rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	acc := decode[PromptAccepted](t, rec)
	e.waitIdle(sid)
	it, err := e.core.d.Store.GetInbox(context.Background(), acc.InboxID)
	if err != nil {
		t.Fatal(err)
	}
	if want := agent.ComposePrompt("go", []agent.SkillBody{{Name: "beta", Body: "BETA BODY"}}, []string{sub}); it.Text != want {
		t.Fatalf("text = %q, want %q", it.Text, want)
	}
	var refs promptRefs
	if err := json.Unmarshal(it.Refs, &refs); err != nil || len(refs.Files) != 1 || refs.Skills[0] != "beta" {
		t.Fatalf("refs = %s (%v)", it.Refs, err)
	}
	parts := e.userParts(t, sid, acc.MessageID)
	if len(parts) != 2 || parts[1].Type != session.PartAttachment {
		t.Fatalf("parts = %+v", parts)
	}
	var a agent.AttachmentData
	_ = json.Unmarshal(parts[1].Data, &a)
	if a.Kind != agent.AttachmentText || a.Text != "file text" || a.Name != "a.txt" {
		t.Fatalf("attachment = %+v", a)
	}
	// Unknown upload and a failing MCP read are rejected without storing.
	sid2 := e.newSession()
	if rec := e.do("POST", "/api/session/"+sid2+"/prompt", promptBody(t, PromptRequest{Text: "x", Files: []FileRef{{Kind: FileRefUpload, UploadID: "upl_missing"}}})); rec.Code != 404 {
		t.Fatalf("unknown upload: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/session/"+sid2+"/prompt", promptBody(t, PromptRequest{Text: "x", Files: []FileRef{{Kind: FileRefMCP, Server: "s", URI: "u://x"}}})); rec.Code != 400 {
		t.Fatalf("mcp without manager: %d %s", rec.Code, rec.Body)
	}
	e.storedNothing(t, sid2)
}

// Feature: skills-mcp-context-composer-parity, Property 9: An unknown name in
// skills[] or agents[] stores nothing.
//
// **Validates: Requirements 5.4**
func TestPromptUnknownNameStoresNothingProperty(t *testing.T) {
	e := refsEnv(t)
	skills := []string{"alpha", "beta"}
	var subs []string
	for _, a := range agent.Subagents(config.Default()) {
		subs = append(subs, a.Name)
	}
	known := map[string]bool{}
	for _, n := range append(append([]string{}, skills...), subs...) {
		known[n] = true
	}
	unknownGen := rapid.StringMatching(`[a-z][a-z0-9-]{0,12}`).Filter(func(s string) bool { return !known[s] })
	rapid.Check(t, func(rt *rapid.T) {
		sk := rapid.SliceOfN(rapid.SampledFrom(skills), 0, 3).Draw(rt, "skills")
		ag := rapid.SliceOfN(rapid.SampledFrom(subs), 0, 3).Draw(rt, "agents")
		bad := unknownGen.Draw(rt, "unknown")
		if rapid.Bool().Draw(rt, "inSkills") {
			i := rapid.IntRange(0, len(sk)).Draw(rt, "at")
			sk = append(sk[:i], append([]string{bad}, sk[i:]...)...)
		} else {
			i := rapid.IntRange(0, len(ag)).Draw(rt, "at")
			ag = append(ag[:i], append([]string{bad}, ag[i:]...)...)
		}
		sid := e.newSession()
		rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(rt, PromptRequest{Text: "hello", Skills: sk, Agents: ag}))
		if rec.Code != 400 {
			rt.Fatalf("skills=%v agents=%v: status %d %s", sk, ag, rec.Code, rec.Body)
		}
		e.storedNothing(rt, sid)
	})
}

// Feature: skills-mcp-context-composer-parity, Property 10: Every file
// reference becomes exactly one attachment part, in order.
//
// **Validates: Requirements 5.5**
func TestPromptFileRefsOrderProperty(t *testing.T) {
	e := refsEnv(t)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	contents := map[string][]byte{"t": []byte("some text"), "i": png, "b": {0, 1, 2, 3}}
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		sid := e.newSession()
		kinds := rapid.SliceOfN(rapid.SampledFrom([]string{"t", "i", "b"}), 0, 6).Draw(rt, "kinds")
		var refs []FileRef
		var names []string
		for _, k := range kinds {
			n++
			name := fmt.Sprintf("f%d.%s", n, k)
			if err := os.WriteFile(filepath.Join(e.dir, name), contents[k], 0o644); err != nil {
				rt.Fatal(err)
			}
			ref := FileRef{Kind: FileRefPath, Path: name}
			if rapid.Bool().Draw(rt, "absolute") {
				ref.Path = filepath.Join(e.dir, name)
			}
			refs = append(refs, ref)
			names = append(names, name)
		}
		rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(rt, PromptRequest{Text: "look", Files: refs}))
		if rec.Code != 202 {
			rt.Fatalf("status %d %s", rec.Code, rec.Body)
		}
		acc := decode[PromptAccepted](t, rec)
		e.waitIdle(sid)
		parts := e.userParts(rt, sid, acc.MessageID)
		if len(parts) != len(refs)+1 || parts[0].Type != session.PartText {
			rt.Fatalf("parts = %d, want %d", len(parts), len(refs)+1)
		}
		for i, p := range parts[1:] {
			var a agent.AttachmentData
			if p.Type != session.PartAttachment || json.Unmarshal(p.Data, &a) != nil {
				rt.Fatalf("part %d = %+v", i, p)
			}
			wantKind := map[string]string{"t": agent.AttachmentText, "i": agent.AttachmentImage, "b": ""}[kinds[i]]
			if a.Name != names[i] || a.Kind != wantKind || filepath.Base(a.Path) != names[i] || p.Ordinal != int64(i+1) {
				rt.Fatalf("part %d = %+v (ordinal %d), want name %s kind %q", i, a, p.Ordinal, names[i], wantKind)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 35: Stored upload
// paths never contain the client-supplied name (resolution half): a File_Ref
// never resolves outside the session folder or the session's upload folder.
//
// **Validates: Requirements 20.6, 21.1, 21.2**
func TestPromptRefResolutionStaysInsideProperty(t *testing.T) {
	e := refsEnv(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(e.dir, secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(e.dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	hostilePaths := []string{rel, secret, "link.txt", "linkdir/secret.txt", "a\x00b.txt", "./" + rel, "sub/../" + rel}
	rapid.Check(t, func(rt *rapid.T) {
		sid := e.newSession()
		if rapid.Bool().Draw(rt, "path") {
			p := rapid.SampledFrom(hostilePaths).Draw(rt, "hostile")
			rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(rt, PromptRequest{Text: "x", Files: []FileRef{{Kind: FileRefPath, Path: p}}}))
			if rec.Code != 403 {
				rt.Fatalf("path %q: status %d %s", p, rec.Code, rec.Body)
			}
		} else {
			// Any client-chosen id: either a plain id under the session's
			// upload folder, or no path at all.
			id := rapid.OneOf(rapid.String(), rapid.SampledFrom([]string{"..", ".", "../" + sid + "/x", "/etc/passwd", "a/b", "x\x00y", "..\\x"})).Draw(rt, "id")
			if p, ok := e.core.uploadPath(sid, id); ok {
				if filepath.Dir(p) != filepath.Join(e.core.d.UploadDir, sid) || filepath.Base(p) != id {
					rt.Fatalf("id %q resolves to %q", id, p)
				}
			}
			rec := e.do("POST", "/api/session/"+sid+"/prompt", promptBody(rt, PromptRequest{Text: "x", Files: []FileRef{{Kind: FileRefUpload, UploadID: id}}}))
			if rec.Code != 404 {
				rt.Fatalf("upload %q: status %d %s", id, rec.Code, rec.Body)
			}
		}
		e.storedNothing(rt, sid)
	})
}
