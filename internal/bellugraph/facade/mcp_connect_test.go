package facade

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestConnectMCPReadRoleWithExtras(t *testing.T) {
	cfg := testCfg(filepath.Join(t.TempDir(), "g"), &bytes.Buffer{})
	cfg.MCPToken = "s3cret" // the in-process session needs no token
	cfg.MCPExtras = func(s *mcpsdk.Server) {
		s.AddTool(&mcpsdk.Tool{Name: "extra_tool", InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
				return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "ok"}}}, nil
			})
	}
	en, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	e := en.(*engine)
	t.Cleanup(func() { e.Close(context.Background()) })
	id := seedHost(t, e)
	sink := &memSink{}
	e.audit = sink

	s, err := ConnectMCP(context.Background(), en)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range res.Tools {
		names[tl.Name] = true
	}
	if !names["extra_tool"] || !names["find_entities"] {
		t.Fatalf("tools %v", names)
	}
	if ar := annotate(t, s, id); !ar.IsError {
		t.Fatalf("annotate_entity must be refused, got %+v", ar)
	}
	if len(sink.recs) != 0 {
		t.Fatalf("audit written for a refused annotate: %+v", sink.recs)
	}
	if n, _ := e.stack.Annotations.Count(); n != 0 {
		t.Fatalf("annotation applied (%d)", n)
	}
}
