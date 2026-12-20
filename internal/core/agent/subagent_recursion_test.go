package agent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// The subagent tool's description lists the usable subagents, and an agent
// that requires a tool (the built-in seek agent needs "seek") checks the tool
// list. That check used to call Toolbox.Specs, which builds the subagent
// description again, and the server died of a stack overflow on the next turn.
func TestSpecsWithSubagentToolDoesNotRecurse(t *testing.T) {
	box := &agent.Toolbox{}
	host := &agent.SubagentHost{Tools: box, Config: func() config.Config { return config.Config{} }}
	sub := tool.NewSubagent(host)
	box.Source = func() []tool.Tool { return []tool.Tool{sub} }

	done := make(chan []string, 1)
	go func() {
		var names []string
		for _, s := range box.Specs() {
			names = append(names, s.Name)
		}
		done <- names
	}()
	select {
	case names := <-done:
		if len(names) != 1 || names[0] != tool.SubagentName {
			t.Fatalf("specs %v, want only the subagent tool", names)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Toolbox.Specs did not return: the subagent description recursed")
	}
	// Without the seek tool on offer the seek agent is left out of the list.
	if desc := sub.Description(); strings.Contains(desc, "- seek") {
		t.Fatalf("seek listed without the seek tool:\n%s", desc)
	}
	if got := box.Names(); len(got) != 1 || got[0] != tool.SubagentName {
		t.Fatalf("names %v", got)
	}
}
