package seek

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

// Call returns the same JSON as the MCP tool; an invalid plan is an error.
func TestCallReportsInvalidPlan(t *testing.T) {
	r := NewRetriever(nil, Config{}, slog.Default())
	text, isErr := r.Call(context.Background(), []byte(`{"unknown": 1}`))
	if !isErr || !strings.Contains(text, `"invalid_plan"`) || !strings.Contains(text, "plan") {
		t.Fatalf("text %q err %v", text, isErr)
	}
}
