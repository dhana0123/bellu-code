package mcp

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// resTransport serves an in-memory server with the given resources and
// prompts. A server with neither fails resources/list.
func resTransport(t *testing.T, name string, uris []string, prompts map[string][]string) (sdk.Transport, error) {
	srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, &sdk.ServerOptions{PageSize: 2})
	for _, u := range uris {
		u := u
		srv.AddResource(&sdk.Resource{URI: u, Name: u, MIMEType: "text/plain"},
			func(_ context.Context, _ *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
				return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: u, MIMEType: "text/plain", Text: "body of " + u}}}, nil
			})
	}
	for p, argNames := range prompts {
		var args []*sdk.PromptArgument
		for _, a := range argNames {
			args = append(args, &sdk.PromptArgument{Name: a})
		}
		srv.AddPrompt(&sdk.Prompt{Name: p, Description: "d " + p, Arguments: args},
			func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				keys := make([]string, 0, len(req.Params.Arguments))
				for k, v := range req.Params.Arguments {
					keys = append(keys, k+"="+v)
				}
				sort.Strings(keys)
				return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{
					{Role: "user", Content: &sdk.TextContent{Text: strings.Join(keys, ";")}}}}, nil
			})
	}
	if len(uris) == 0 && len(prompts) == 0 {
		// A server with nothing to offer fails resources/list.
		srv.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
			return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
				if method == "resources/list" {
					return nil, fmt.Errorf("list failed")
				}
				return next(ctx, method, req)
			}
		})
		sdk.AddTool(srv, &sdk.Tool{Name: "noop"}, func(_ context.Context, _ *sdk.CallToolRequest, _ echoArgs) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{}, nil, nil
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

// Feature: skills-mcp-context-composer-parity, Property 19: Resource aggregation is partial-failure tolerant
func TestPropertyResourceAggregation(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 5).Draw(rt, "servers")
		serve := map[string][]string{}
		want := map[string]config.MCPServer{}
		var expect []string
		var failing []string
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("s%d", i)
			want[name] = local()
			if rapid.Bool().Draw(rt, "fails") {
				serve[name] = nil
				failing = append(failing, name)
				continue
			}
			k := rapid.IntRange(1, 5).Draw(rt, "resources")
			for j := 0; j < k; j++ {
				u := fmt.Sprintf("file:///%s/r%d", name, j)
				serve[name] = append(serve[name], u)
				expect = append(expect, name+" "+u)
			}
		}
		m := New(Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
			return resTransport(t, name, serve[name], nil)
		}})
		defer m.Close()
		m.Apply(want)
		m.Wait()
		got, errs := m.Resources(context.Background())
		var have []string
		for _, r := range got {
			have = append(have, r.Server+" "+r.URI)
		}
		sort.Strings(expect)
		sort.Strings(have)
		if !reflect.DeepEqual(append([]string{}, expect...), append([]string{}, have...)) {
			rt.Fatalf("resources %v, want %v", have, expect)
		}
		for i := 1; i < len(got); i++ {
			if got[i-1].Server > got[i].Server {
				rt.Fatalf("not ordered by server: %v", got)
			}
		}
		for _, f := range failing {
			if errs[f] == nil {
				rt.Fatalf("server %s should report an error", f)
			}
		}
		if len(errs) != len(failing) {
			rt.Fatalf("errors %v, want %v", errs, failing)
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 21: Positional arguments map onto declared prompt argument names
func TestPropertyPromptArgMapping(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 6).Draw(rt, "names")
		names := make([]string, n)
		toks := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("a%d", i)
			toks[i] = rapid.StringMatching(`[A-Za-z0-9_./-]{1,8}`).Draw(rt, "tok")
		}
		sep := func() string { return rapid.StringMatching(`[ \t\n]{1,3}`).Draw(rt, "sep") }
		input := sep()[:0]
		for i, tk := range toks {
			if i > 0 {
				input += sep()
			}
			input += tk
		}
		got := MapPromptArgs(names, " "+input+"\t")
		for i, nm := range names {
			if got[nm] != toks[i] {
				rt.Fatalf("%s = %q, want %q", nm, got[nm], toks[i])
			}
		}
		// The mapped arguments reach the server unchanged.
		m := New(Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
			return resTransport(t, name, nil, map[string][]string{"p": names})
		}})
		defer m.Close()
		m.Apply(map[string]config.MCPServer{"srv": local()})
		m.Wait()
		msgs, err := m.GetPrompt(context.Background(), "srv", "p", got)
		if err != nil || len(msgs) != 1 {
			rt.Fatalf("GetPrompt: %v %v", msgs, err)
		}
		var exp []string
		for i, nm := range names {
			exp = append(exp, nm+"="+toks[i])
		}
		sort.Strings(exp)
		if msgs[0].Text != strings.Join(exp, ";") {
			rt.Fatalf("server saw %q, want %q", msgs[0].Text, strings.Join(exp, ";"))
		}
	})
}

func TestMapPromptArgsExtraJoinedIntoLast(t *testing.T) {
	got := MapPromptArgs([]string{"a", "b"}, "x  y z\tw")
	if got["a"] != "x" || got["b"] != "y z w" {
		t.Fatalf("%v", got)
	}
	if got := MapPromptArgs([]string{"a", "b"}, "x"); len(got) != 1 || got["a"] != "x" {
		t.Fatalf("%v", got)
	}
	if got := MapPromptArgs(nil, "x"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestReadResourceAndPrompts(t *testing.T) {
	m := New(Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
		return resTransport(t, name, []string{"file:///a"}, map[string][]string{"hello": {"who"}})
	}})
	defer m.Close()
	m.Apply(map[string]config.MCPServer{"srv": local()})
	m.Wait()
	ctx := context.Background()
	text, mime, err := m.ReadResource(ctx, "srv", "file:///a")
	if err != nil || text != "body of file:///a" || mime != "text/plain" {
		t.Fatalf("%q %q %v", text, mime, err)
	}
	if _, _, err := m.ReadResource(ctx, "srv", "file:///missing"); err == nil {
		t.Fatal("want error for missing resource")
	}
	if _, _, err := m.ReadResource(ctx, "nope", "x"); err == nil {
		t.Fatal("want error for unknown server")
	}
	ps := m.Prompts(ctx)
	if len(ps) != 1 || ps[0].Server != "srv" || ps[0].Name != "hello" || !reflect.DeepEqual(ps[0].Arguments, []string{"who"}) {
		t.Fatalf("%+v", ps)
	}
	if _, err := m.GetPrompt(ctx, "nope", "hello", nil); err == nil {
		t.Fatal("want error for unknown server")
	}
}
