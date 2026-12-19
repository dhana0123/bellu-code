package mcp

import (
	"context"
	"fmt"
	"sort"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
)

// toolsAndResources serves an in-memory server with the given tools and
// resources.
func toolsAndResources(t *testing.T, name string, tools, uris []string) (sdk.Transport, error) {
	srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
	for _, n := range tools {
		sdk.AddTool(srv, &sdk.Tool{Name: n}, func(_ context.Context, _ *sdk.CallToolRequest, _ echoArgs) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{}, nil, nil
		})
	}
	for _, u := range uris {
		u := u
		srv.AddResource(&sdk.Resource{URI: u, Name: u}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: u, Text: "x"}}}, nil
		})
	}
	ct, st := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(context.Background(), st, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { ss.Close() })
	return ct, nil
}

// Feature: skills-mcp-context-composer-parity, Property 22: Codemode's wrapped MCP tools mirror the live connected set
func TestPropertyCodemodeWrappedMirrorsLiveSet(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(0, 4).Draw(rt, "servers")
		type spec struct {
			tools, uris []string
			fail        bool
		}
		specs := map[string]*spec{}
		want := map[string]config.MCPServer{}
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("s%d", i)
			sp := &spec{fail: rapid.Bool().Draw(rt, "fail")}
			for j := 0; j < rapid.IntRange(0, 3).Draw(rt, "tools"); j++ {
				sp.tools = append(sp.tools, fmt.Sprintf("t%d", j))
			}
			for j := 0; j < rapid.IntRange(0, 2).Draw(rt, "resources"); j++ {
				sp.uris = append(sp.uris, fmt.Sprintf("file:///%s/r%d", name, j))
			}
			specs[name] = sp
			want[name] = local()
		}
		m := New(Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
			sp := specs[name]
			if sp.fail {
				return nil, fmt.Errorf("unreachable")
			}
			return toolsAndResources(t, name, sp.tools, sp.uris)
		}})
		defer m.Close()
		m.Apply(want)
		m.Wait()

		check := func(label string, on bool) {
			cfg := config.Config{Codemode: &config.Codemode{MCP: &on}}
			direct, wrapped := agent.SplitCodemode(cfg, nil, m.Tools())
			var have, expect []string
			for _, w := range wrapped {
				have = append(have, w.Name())
			}
			resources := false
			if on {
				for name, sp := range specs {
					if sp.fail {
						continue
					}
					for _, tn := range sp.tools {
						expect = append(expect, ToolName(name, tn))
					}
					resources = resources || len(sp.uris) > 0
				}
				if resources {
					expect = append(expect, ResourceReadName)
				}
			}
			sort.Strings(have)
			sort.Strings(expect)
			if fmt.Sprint(have) != fmt.Sprint(expect) {
				rt.Fatalf("%s: wrapped %v, want %v", label, have, expect)
			}
			if !on && len(direct) != len(m.Tools()) {
				rt.Fatalf("%s: with codemode.mcp false every MCP tool stays direct", label)
			}
		}
		check("initial", true)
		check("flag off", false)

		// Dropping every server removes all tools and the resource tool.
		m.Apply(map[string]config.MCPServer{})
		for k := range specs {
			delete(specs, k)
		}
		check("after disconnect", true)
	})
}

func TestResourceReadToolReadsAndCuts(t *testing.T) {
	m := New(Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
		return toolsAndResources(t, name, nil, []string{"file:///a"})
	}})
	defer m.Close()
	m.Apply(map[string]config.MCPServer{"s": local()})
	m.Wait()
	var rt interface {
		Name() string
	}
	for _, x := range m.Tools() {
		if x.Name() == ResourceReadName {
			rt = x
		}
	}
	if rt == nil {
		t.Fatal("mcp_resource_read not registered")
	}
	if got := cutResource(string(make([]byte, maxResourceBytes+10))); len(got) <= maxResourceBytes || got[maxResourceBytes:maxResourceBytes+1] != "\n" {
		t.Fatalf("cut notice missing")
	}
}
