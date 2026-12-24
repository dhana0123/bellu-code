package google

import (
	"encoding/json"
	"testing"
)

// **Validates: Requirements 6.5**
func TestToolImageGoldenLegacy(t *testing.T) {
	p := New(Config{})
	got, err := json.MarshalIndent(p.buildBody(toolImageRequest("gemini-2.5-flash")), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "tool_image_legacy", got)
}
