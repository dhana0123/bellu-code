package agent

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func imageToolMsg(meta map[string]any) session.MessageWithParts {
	d := map[string]any{"tool": "read", "input": map[string]string{"path": "a.png"}, "status": "completed", "output": "Image read successfully"}
	if meta != nil {
		d["metadata"] = meta
	}
	b, _ := json.Marshal(d)
	return assistantMsg("p", "m", session.Part{Type: session.PartTool, CallID: "c1", Data: b})
}

var pngMeta = map[string]any{"mime": "image/png", "base64": base64.StdEncoding.EncodeToString([]byte("PNGDATA")), "name": "a.png"}

// Validates: Requirements 6.1
func TestToolResultImageIsCarried(t *testing.T) {
	out := appendAssistantImages(nil, imageToolMsg(pngMeta), true, "p", "m")
	r := out[1]
	if len(r.ToolImages) != 1 || r.ToolImages[0].MediaType != "image/png" || string(r.ToolImages[0].Data) != "PNGDATA" {
		t.Fatalf("ToolImages = %+v", r.ToolImages)
	}
	if r.Text != "Image read successfully" {
		t.Fatalf("Text = %q", r.Text)
	}
}

// Validates: Requirements 6.7
func TestToolResultImageBecomesNoteWithoutImageInput(t *testing.T) {
	out := appendAssistantImages(nil, imageToolMsg(pngMeta), false, "p", "m")
	r := out[1]
	if len(r.ToolImages) != 0 || !strings.Contains(r.Text, "a.png") || !strings.Contains(r.Text, "does not accept images") {
		t.Fatalf("got %+v", r)
	}
}

// Validates: Requirements 6.8
func TestToolResultWithoutImageIsUnchanged(t *testing.T) {
	for _, images := range []bool{true, false} {
		out := appendAssistantImages(nil, imageToolMsg(map[string]any{"truncated": false}), images, "p", "m")
		r := out[1]
		if len(r.ToolImages) != 0 || r.Text != "Image read successfully" {
			t.Fatalf("images=%v got %+v", images, r)
		}
	}
}
