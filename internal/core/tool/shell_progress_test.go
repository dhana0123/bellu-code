package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestShellReportsOutputThroughProgress(t *testing.T) {
	paths, err := NewPaths(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	call := Call{ID: "c", SessionID: "s", Input: json.RawMessage(`{"command":"printf 'héllo\\n'; echo done"}`),
		Progress: func(m map[string]any) { got.WriteString(m[ProgressOutputDelta].(string)) }}
	res, err := NewShell(paths).Run(context.Background(), call)
	if err != nil || res.IsError {
		t.Fatalf("run: %v %+v", err, res)
	}
	if got.String() != "héllo\ndone\n" {
		t.Fatalf("progress got %q", got.String())
	}
}
