package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
)

func TestSecureAgentLabelsAndList(t *testing.T) {
	all := Agents(config.Config{})
	if _, ok := all["secure"]; ok {
		t.Fatal("there must be no secure agent")
	}
	if got := Names(all); !slices.Equal(got, []string{"build", "explore", "general", "plan", "seek"}) {
		t.Fatalf("agents = %v", got)
	}
	if all[Build].Label != "Secure Build" || all[Plan].Label != "Secure Plan" {
		t.Fatalf("labels %q %q", all[Build].Label, all[Plan].Label)
	}
	over := Agents(config.Config{Agents: map[string]config.Agent{"build": {Label: "Mine"}}})
	if over[Build].Label != "Mine" || over[Build].Name != Build {
		t.Fatalf("override %+v", over[Build])
	}
}

func TestSecureFindingsPermissions(t *testing.T) {
	all := Agents(config.Config{})
	eval := func(agent, op string) string {
		return permission.Evaluate(nil, all[agent].Permissions, "findings", op)
	}
	for _, a := range []string{Build, General} {
		if eval(a, "read") != config.ActionAllow || eval(a, "update") != config.ActionAsk || eval(a, "rescan") != config.ActionAsk {
			t.Errorf("%s: read=%s update=%s rescan=%s", a, eval(a, "read"), eval(a, "update"), eval(a, "rescan"))
		}
	}
	for _, a := range []string{Plan, Explore, Seek} {
		if eval(a, "read") != config.ActionAllow || eval(a, "update") != config.ActionDeny || eval(a, "rescan") != config.ActionDeny {
			t.Errorf("%s: read=%s update=%s rescan=%s", a, eval(a, "read"), eval(a, "update"), eval(a, "rescan"))
		}
	}
	for _, a := range []string{Build, Plan, General, Explore, Seek} {
		for _, tl := range []string{"sbom", "graph"} {
			if !all[a].ToolEnabled(tl) || permission.Evaluate(nil, all[a].Permissions, tl, tl) != config.ActionAllow {
				t.Errorf("%s does not get %s", a, tl)
			}
		}
		if !all[a].ToolEnabled("findings") {
			t.Errorf("%s does not get findings", a)
		}
	}
}

func TestSecurePromptsAndGuidance(t *testing.T) {
	all := Agents(config.Config{})
	for _, want := range []string{"Secure Build", "seek subagent", "in_progress", "rescan", "question tool", `"Security" note`} {
		if !strings.Contains(all[Build].Prompt, want) {
			t.Errorf("build prompt lacks %q", want)
		}
	}
	for _, want := range []string{"Secure Plan", "open findings", "SBOM", `"Security" section`, "seek subagent", "read-only"} {
		if !strings.Contains(all[Plan].Prompt, want) {
			t.Errorf("plan prompt lacks %q", want)
		}
	}
	if !strings.Contains(all[General].Prompt, "findings, sbom and graph") {
		t.Error("general prompt lacks the security note")
	}
	for _, n := range []string{"findings", "sbom", "graph"} {
		if guidance[n] == "" {
			t.Errorf("no guidance for %s", n)
		}
	}
}
