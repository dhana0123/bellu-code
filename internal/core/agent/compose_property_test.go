package agent

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func attachmentPart(a AttachmentData) session.Part {
	b, _ := json.Marshal(a)
	return session.Part{Type: session.PartAttachment, Data: b}
}

func userMsg(parts ...session.Part) []session.MessageWithParts {
	return []session.MessageWithParts{{Message: session.Message{Role: session.RoleUser}, Parts: parts}}
}

// Feature: skills-mcp-context-composer-parity, Property 8: Prompt expansion includes one derived passage per skill and per agent
//
// **Validates: Requirements 5.2, 5.3**
func TestProperty8PromptExpansion(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		names := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{3,8}`), 0, 6, func(s string) string { return s }).Draw(t, "names")
		var skills []SkillBody
		var agents []string
		var other []string
		for i, n := range names {
			switch i % 3 {
			case 0:
				skills = append(skills, SkillBody{Name: n, Body: "BODY<" + n + ">" + rapid.StringMatching(`[A-Za-z0-9 ]{0,20}`).Draw(t, "body")})
			case 1:
				agents = append(agents, n)
			default:
				other = append(other, n)
			}
		}
		text := rapid.StringMatching(`[A-Za-z ]{0,30}`).Draw(t, "text")
		out := ComposePrompt(text, skills, agents)
		if !strings.HasPrefix(out, text) {
			t.Fatalf("typed text not kept: %q", out)
		}
		for _, s := range skills {
			if strings.Count(out, s.Body) != 1 {
				t.Fatalf("skill %s body count != 1 in %q", s.Name, out)
			}
		}
		for _, a := range agents {
			if strings.Count(out, "the "+`"`+a+`"`+" subagent") != 1 {
				t.Fatalf("agent %s hint count != 1 in %q", a, out)
			}
		}
		for _, o := range other {
			if strings.Contains(out, "BODY<"+o+">") || strings.Contains(out, `"`+o+`" subagent`) {
				t.Fatalf("unnamed %s present in %q", o, out)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 11: Inline text content is cut at 200 KiB with a notice exactly when it is too long
//
// **Validates: Requirements 5.6, 11.3**
func TestProperty11InlineTextCut(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.OneOf(
			rapid.IntRange(0, 50),
			rapid.IntRange(MaxInlineBytes-3, MaxInlineBytes+3),
			rapid.IntRange(MaxInlineBytes+1, MaxInlineBytes+5000),
		).Draw(t, "len")
		unit := rapid.StringMatching(`[a-z\n]{1,7}`).Draw(t, "unit")
		content := strings.Repeat(unit, n/len(unit)+1)[:n]
		out := InlineText("f.txt", content)
		const notice = "[content cut at 200 KiB"
		if n > MaxInlineBytes {
			if !strings.HasPrefix(out, "f.txt:\n```\n"+content[:MaxInlineBytes]+"\n```\n") {
				t.Fatalf("cut is not at 200 KiB (len %d)", n)
			}
			if !strings.Contains(out, notice) {
				t.Fatalf("missing notice")
			}
		} else {
			if !strings.Contains(out, "\n"+content+"\n") || strings.Contains(out, notice) {
				t.Fatalf("content changed or notice present (len %d)", n)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 12: Image attachments follow the model's image capability
//
// **Validates: Requirements 5.7, 5.8**
func TestProperty12ImageCapability(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[a-z]{1,8}\.png`).Draw(t, "name")
		data := rapid.SliceOfN(rapid.Byte(), 1, 64).Draw(t, "data")
		part := attachmentPart(AttachmentData{
			Name: name, Mime: "image/png", Kind: AttachmentImage,
			Data: base64.StdEncoding.EncodeToString(data),
		})
		build := func(images bool) provider.Message {
			req, err := BuildRequest(RequestInput{History: userMsg(textPart("hi"), part), Images: images})
			if err != nil {
				t.Fatal(err)
			}
			return req.Messages[len(req.Messages)-1]
		}
		on, off := build(true), build(false)
		if len(on.Images) != 1 || string(on.Images[0].Data) != string(data) || on.Images[0].MediaType != "image/png" {
			t.Fatalf("flag on: images = %+v", on.Images)
		}
		if strings.Contains(on.Text, name) {
			t.Fatalf("flag on: note present: %q", on.Text)
		}
		if len(off.Images) != 0 || !strings.Contains(off.Text, name) {
			t.Fatalf("flag off: images=%d text=%q", len(off.Images), off.Text)
		}
	})
}

func TestTextAttachmentInlinedInRequest(t *testing.T) {
	part := attachmentPart(AttachmentData{Name: "a.go", Mime: "text/plain", Kind: AttachmentText, Text: "package a\n"})
	req, err := BuildRequest(RequestInput{History: userMsg(textPart("see"), part)})
	if err != nil {
		t.Fatal(err)
	}
	got := req.Messages[0].Text
	if want := "see\na.go:\n```\npackage a\n\n```"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestInlineTextFenceGrows(t *testing.T) {
	out := InlineText("x.md", "a ``` b")
	if !strings.Contains(out, "````\na ``` b\n````") {
		t.Fatalf("fence did not grow: %q", out)
	}
}
