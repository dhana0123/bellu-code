package agent_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

type longTool struct{ text string }

func (longTool) Name() string                    { return "long" }
func (longTool) Description() string             { return "long" }
func (longTool) InputSchema() *jsonschema.Schema { return &jsonschema.Schema{Type: "object"} }
func (longTool) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: "long"}, nil
}
func (l longTool) Run(context.Context, tool.Call) (tool.Result, error) {
	return tool.Result{Text: l.text}, nil
}

func TestToolboxCutsLongOutputAndRecordsSpill(t *testing.T) {
	full := strings.Repeat("line\n", 10)
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "long", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}, provider.Finish{Reason: provider.FinishStop}}})
	_, st, bus, sid := setup(t, p)
	pm := permission.New(bus, config.Permissions{"*": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, longTool{full})
	dir := t.TempDir()
	box.Output = func() tool.Spill { return tool.Spill{Dir: dir, MaxLines: 3, MaxBytes: 1000} }
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: box})
	if _, err := r.Start(context.Background(), agent.PromptInput{Text: "hi", Agent: agent.Agent{Name: "build"}, Model: "fake/m"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	var d struct {
		Output string `json:"output"`
		Spill  *struct {
			Path  string `json:"path"`
			Lines int    `json:"lines"`
			Bytes int    `json:"bytes"`
		} `json:"spill"`
	}
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type == session.PartTool {
				_ = json.Unmarshal(part.Data, &d)
			}
		}
	}
	if d.Spill == nil || d.Spill.Lines != 10 || d.Spill.Bytes != len(full) {
		t.Fatalf("spill = %+v", d.Spill)
	}
	if !strings.HasPrefix(d.Output, "line\nline\nline\n\n[Output cut: showing lines 1-3 of 10.") {
		t.Fatalf("output = %q", d.Output)
	}
	b, err := os.ReadFile(d.Spill.Path)
	if err != nil || string(b) != full {
		t.Fatalf("spill file = %q, %v", b, err)
	}
}
