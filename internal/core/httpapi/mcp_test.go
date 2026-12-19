package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
)

// mcpEnv is an env with an MCP manager whose transport is supplied by the
// test and whose config reloads feed the manager.
func mcpEnv(t *testing.T, tr mcp.TransportFunc) (*env, *mcp.Manager) {
	t.Helper()
	e := newEnv(t)
	old := ConfigReloadWait
	ConfigReloadWait = 10 * time.Millisecond
	t.Cleanup(func() { ConfigReloadWait = old })
	mgr := mcp.New(mcp.Options{Publisher: e.bus, Transport: tr})
	t.Cleanup(mgr.Close)
	snap := e.core.d.Config
	opts := config.Options{Project: e.dir, Home: e.dir, Getenv: func(string) string { return "" }}
	e.core.d.MCP = mgr
	e.core.d.Reload = func() error {
		r, err := config.Load(opts)
		if err != nil {
			return err
		}
		snap.Store(r)
		mgr.OnConfig(r)
		return nil
	}
	return e, mgr
}

func okServer(t *testing.T) mcp.TransportFunc {
	return func(name string, _ config.MCPServer) (sdk.Transport, error) {
		srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
		ct, st := sdk.NewInMemoryTransports()
		if _, err := srv.Connect(context.Background(), st, nil); err != nil {
			return nil, err
		}
		return ct, nil
	}
}

const localDef = `{"type":"local","command":["x"]}`

func TestMCPCreateConflictAndDelete(t *testing.T) {
	e, mgr := mcpEnv(t, okServer(t))
	rec := e.do("POST", "/api/mcp", `{"name":"a","server":`+localDef+`}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if st := decode[mcp.Status](t, rec); st.Name != "a" {
		t.Fatalf("status = %+v", st)
	}
	if rec = e.do("POST", "/api/mcp", `{"name":"a","server":`+localDef+`}`); rec.Code != 409 {
		t.Fatalf("existing: %d %s", rec.Code, rec.Body)
	}
	mgr.Wait()
	if err := e.core.d.Credentials.Set("mcp:a", credential.Credential{Type: "oauth", Access: "t"}); err != nil {
		t.Fatal(err)
	}
	if rec = e.do("DELETE", "/api/mcp/a", ""); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, found, _ := e.core.d.Credentials.Get("mcp:a"); found {
		t.Fatal("credential kept")
	}
	if len(mgr.Statuses()) != 0 {
		t.Fatalf("statuses = %+v", mgr.Statuses())
	}
}

func TestMCPUnknownIs404(t *testing.T) {
	e, _ := mcpEnv(t, okServer(t))
	for _, c := range [][2]string{{"DELETE", "/api/mcp/nope"}, {"POST", "/api/mcp/nope/connect"}, {"POST", "/api/mcp/nope/disconnect"}} {
		if rec := e.do(c[0], c[1], ""); rec.Code != 404 {
			t.Fatalf("%v: %d %s", c, rec.Code, rec.Body)
		}
	}
}

func TestMCPDisconnectPublishesDisabled(t *testing.T) {
	e, mgr := mcpEnv(t, okServer(t))
	e.do("POST", "/api/mcp", `{"name":"a","server":`+localDef+`}`)
	mgr.Wait()
	rec := e.do("POST", "/api/mcp/a/disconnect", "")
	if rec.Code != 200 || decode[mcp.Status](t, rec).Status != mcp.StateDisabled {
		t.Fatalf("disconnect: %d %s", rec.Code, rec.Body)
	}
	found := false
	for _, ev := range e.bus.Snapshot() {
		if ev.Type == "mcp.status" && strings.Contains(string(ev.Data), `"disabled"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("no disabled mcp.status event")
	}
	rec = e.do("POST", "/api/mcp/a/connect", "")
	if rec.Code != 200 {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	mgr.Wait()
	if s := mgr.Statuses(); len(s) != 1 || s[0].Status != mcp.StateConnected {
		t.Fatalf("statuses = %+v", s)
	}
}

func TestMCPConnectRetriesFailedServer(t *testing.T) {
	var calls atomic.Int32
	good := okServer(t)
	e, mgr := mcpEnv(t, func(n string, c config.MCPServer) (sdk.Transport, error) {
		if calls.Add(1) == 1 {
			return nil, context.DeadlineExceeded
		}
		return good(n, c)
	})
	e.do("POST", "/api/mcp", `{"name":"a","server":`+localDef+`}`)
	mgr.Wait()
	if s := mgr.Statuses(); s[0].Status != mcp.StateFailed {
		t.Fatalf("want failed, got %+v", s)
	}
	if rec := e.do("POST", "/api/mcp/a/connect", ""); rec.Code != 200 {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	mgr.Wait()
	if s := mgr.Statuses(); s[0].Status != mcp.StateConnected || calls.Load() != 2 {
		t.Fatalf("statuses = %+v calls=%d", s, calls.Load())
	}
}

func TestMCPResourceListEmpty(t *testing.T) {
	e, _ := mcpEnv(t, okServer(t))
	rec := e.do("GET", "/api/mcp/resource", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out map[string]json.RawMessage
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if string(out["data"]) != "[]" || string(out["errors"]) != "{}" {
		t.Fatalf("body = %s", rec.Body)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 14: An MCP server definition is accepted exactly when it is well-formed
// **Validates: Requirements 8.4**
func TestProperty14ServerDefinitionValidation(t *testing.T) {
	e, _ := mcpEnv(t, okServer(t))
	var n atomic.Int32
	rapid.Check(t, func(rt *rapid.T) {
		typ := rapid.SampledFrom([]string{"local", "remote", "", "other"}).Draw(rt, "type")
		cmd := rapid.SliceOfN(rapid.SampledFrom([]string{"", "x", "node"}), 0, 3).Draw(rt, "command")
		url := rapid.SampledFrom([]string{"", "http://h/mcp"}).Draw(rt, "url")
		srv := McpServerBody{Type: typ, Command: cmd, URL: url}
		want := (typ == "local" && len(cmd) > 0 && cmd[0] != "") || (typ == "remote" && url != "")
		body, _ := json.Marshal(McpCreateRequest{Name: "p" + string(rune('a'+n.Add(1)%26)) + strings.Repeat("z", int(n.Load())), Server: srv})
		rec := e.do("POST", "/api/mcp", string(body))
		if want && rec.Code != 201 {
			rt.Fatalf("well-formed %+v rejected: %d %s", srv, rec.Code, rec.Body)
		}
		if !want && rec.Code != 400 {
			rt.Fatalf("malformed %+v answered %d %s", srv, rec.Code, rec.Body)
		}
	})
}
