package agent_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

type fakeRetriever struct{ got json.RawMessage }

func (f *fakeRetriever) Retrieve(_ context.Context, args json.RawMessage) (string, bool) {
	f.got = args
	return `{"status":"ok","units":[{"cwe_id":"CWE-89","candidates":[{"cve_id":"CVE-2024-0001"}]}]}`, false
}

// The seek agent may call only the seek tool, stops after 4 steps and asks
// nobody; it is offered only while the seek tool is.
func TestSeekAgentToolsAndAvailability(t *testing.T) {
	a, err := agent.Resolve(config.Config{}, agent.Seek)
	if err != nil {
		t.Fatal(err)
	}
	pool := append(append([]string{}, agent.DefaultTools...), "srv_lookup")
	if got := a.EnabledTools(pool); !slices.Equal(got, []string{"seek", "findings", "sbom", "graph"}) {
		t.Fatalf("seek tools = %v", got)
	}
	if a.Steps != 4 || a.Mode != agent.ModeSubagent || a.Prompt == "" || a.Requires != "seek" {
		t.Fatalf("seek = %+v", a)
	}
	explore, _ := agent.Resolve(config.Config{}, agent.Explore)
	if explore.ToolEnabled("seek") {
		t.Fatal("explore may call seek")
	}

	names := func(h *agent.SubagentHost) []string {
		var out []string
		for _, s := range h.Subagents() {
			out = append(out, s.Name)
		}
		return out
	}
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	without := &agent.SubagentHost{Tools: agent.NewToolbox(pm, tool.NewSeek(nil))}
	if slices.Contains(names(without), agent.Seek) {
		t.Fatal("seek offered without the knowledge graph")
	}
	with := &agent.SubagentHost{Tools: agent.NewToolbox(pm, tool.NewSeek(&fakeRetriever{}))}
	if !slices.Contains(names(with), agent.Seek) {
		t.Fatalf("seek not offered: %v", names(with))
	}
}

func TestSeekSubagentRefusedWithoutTool(t *testing.T) {
	h, _, parentID := subagentHost(t, fake.New(textTurn("x")))
	h.Config = func() config.Config { return config.Config{} }
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	h.Tools = agent.NewToolbox(pm, tool.NewSeek(nil))
	_, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: agent.Seek, Prompt: "check this"})
	if err == nil || !strings.Contains(err.Error(), "needs the seek tool") {
		t.Fatalf("err = %v", err)
	}
}

// The seek subagent plans, calls the seek tool and answers with what it found.
func TestSeekSubagentRunsTheTool(t *testing.T) {
	ret := &fakeRetriever{}
	args := `{"plan":{"language":"go","reasoning":"builds SQL from input","weaknesses":[{"cwe_id":"CWE-89","root_cause":"string concatenation","code_snippet":"q := \"... \" + id"}]}}`
	p := fake.New(
		fake.Turn{Parts: []provider.Part{provider.ToolCall{ID: "s1", Name: "seek", Arguments: []byte(args)}, provider.Finish{Reason: provider.FinishToolCalls}}},
		textTurn("CWE-89: CVE-2024-0001 was fixed by using placeholders."),
	)
	h, st, parentID := subagentHost(t, p)
	h.Config = func() config.Config { return config.Config{} }
	pm := permission.New(nil, nil)
	box := agent.NewToolbox(pm, tool.NewSeek(ret))
	h.Tools = box
	res, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: agent.Seek, Prompt: "a login handler that builds SQL"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "CVE-2024-0001") || !strings.Contains(string(ret.got), "CWE-89") {
		t.Fatalf("result %q, retriever got %s", res.Text, ret.got)
	}
	// The call ran without asking: the seek agent's own rule allows it.
	if len(pm.List("")) != 0 {
		t.Fatal("seek asked for permission")
	}
	msgs, _ := st.Messages(context.Background(), res.SessionID)
	if d := storedToolPart(t, st, res.SessionID, "s1"); d["status"] != "completed" || len(msgs) < 3 {
		t.Fatalf("tool part = %v", d)
	}
}
