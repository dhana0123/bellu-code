package anthropic

import (
	"encoding/json"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: opencode-parity-gaps, Property 7: Requests without tool images are unchanged
//
// A tool result with no image (ToolImages nil or empty) encodes the same
// body, and the body carries no image part. User images are removed so any
// image part found would come from a tool result.
//
// **Validates: Requirements 6.8**
func TestProperty7ToolImageAbsentBodyUnchanged(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := New(Config{})
		req := streamprop.GenRequest(t, []string{"claude-sonnet-4-5", "claude-opus-4-6"})
		msgs := make([]provider.Message, len(req.Messages))
		for i, m := range req.Messages {
			m.Images = nil
			m.ToolImages = nil
			msgs[i] = m
		}
		req.Messages = msgs
		withEmpty := req
		withEmpty.Messages = make([]provider.Message, len(msgs))
		for i, m := range msgs {
			if m.Role == provider.RoleToolResult {
				m.ToolImages = []provider.Image{}
			}
			withEmpty.Messages[i] = m
		}
		a, b := body(t, p, req), body(t, p, withEmpty)
		if a != b {
			t.Fatalf("empty ToolImages changed the body:\n%s\n%s", a, b)
		}
		for _, bad := range []string{`"type":"image"`, `"source"`} {
			if strings.Contains(a, bad) {
				t.Fatalf("image field %q in a body without images: %s", bad, a)
			}
		}
	})
}
func body(t *rapid.T, p *Provider, r provider.Request) string {
	raw, err := json.Marshal(p.buildBody(r))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
