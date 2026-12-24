package bedrock

import (
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: opencode-parity-gaps, Property 7: Requests without tool images are unchanged
//
// A tool result with no image (ToolImages nil or empty) builds the same
// Converse input, and no image block appears. User images are removed so any
// image block found would come from a tool result.
//
// **Validates: Requirements 6.8**
func TestProperty7ToolImageAbsentBodyUnchanged(t *testing.T) {
	models := []string{
		"anthropic.claude-sonnet-4-5-20250929-v1:0",
		"amazon.nova-2-lite-v1:0",
		"meta.llama3-70b-instruct-v1:0",
	}
	rapid.Check(t, func(t *rapid.T) {
		p := New(Config{})
		req := streamprop.GenRequest(t, models)
		base := make([]provider.Message, len(req.Messages))
		empty := make([]provider.Message, len(req.Messages))
		for i, m := range req.Messages {
			m.Images, m.ToolImages = nil, nil
			base[i] = m
			if m.Role == provider.RoleToolResult {
				m.ToolImages = []provider.Image{}
			}
			empty[i] = m
		}
		reqA, reqB := req, req
		reqA.Messages, reqB.Messages = base, empty
		a, _, err := p.build(reqA)
		if err != nil {
			t.Fatal(err)
		}
		b, _, err := p.build(reqB)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("empty ToolImages changed the input:\n%+v\n%+v", a, b)
		}
		for _, m := range a.Messages {
			for _, c := range m.Content {
				switch c := c.(type) {
				case *types.ContentBlockMemberImage:
					t.Fatalf("image block in a request without images")
				case *types.ContentBlockMemberToolResult:
					for _, rc := range c.Value.Content {
						if _, ok := rc.(*types.ToolResultContentBlockMemberImage); ok {
							t.Fatalf("tool result image in a request without images")
						}
					}
				}
			}
		}
	})
}
