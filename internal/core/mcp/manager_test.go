package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// testEnv serves in-process MCP servers over in-memory transports and lets a
// test cut a connection or make a server hang.
type testEnv struct {
	t *testing.T

	mu       sync.Mutex
	tools    map[string][]string // server -> tool names
	hang     map[string]bool
	sessions map[string]*sdk.ServerSession
}

func newEnv(t *testing.T) *testEnv {
	return &testEnv{t: t, tools: map[string][]string{}, hang: map[string]bool{}, sessions: map[string]*sdk.ServerSession{}}
}

type echoArgs struct {
	Text string `json:"text"`
}

func (e *testEnv) transport(name string, _ config.MCPServer) (sdk.Transport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hang[name] {
		return hangTransport{}, nil
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, &sdk.ServerOptions{PageSize: 2})
	for _, n := range e.tools[name] {
		n := n
		sdk.AddTool(srv, &sdk.Tool{Name: n, Description: "tool " + n},
			func(_ context.Context, _ *sdk.CallToolRequest, a echoArgs) (*sdk.CallToolResult, any, error) {
				if a.Text == "boom" {
					return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "exploded"}}}, nil, nil
				}
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: n + ":" + a.Text}}}, nil, nil
			})
	}
	ct, st := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(context.Background(), st, nil)
	if err != nil {
		return nil, err
	}
	e.sessions[name] = ss
	e.t.Cleanup(func() { ss.Close() })
	return ct, nil
}

func (e *testEnv) cut(name string) {
	e.mu.Lock()
	ss := e.sessions[name]
	e.mu.Unlock()
	ss.Close()
}

// hangTransport never completes Connect until the context ends.
type hangTransport struct{}

func (hangTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func local() config.MCPServer {
	return config.MCPServer{Type: "local", Command: []string{"unused"}}
}

func status(t *testing.T, m *Manager, name string) Status {
	t.Helper()
	for _, s := range m.Statuses() {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no status for %q", name)
	return Status{}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// settle waits until no server is still connecting.
func settle(t *testing.T, m *Manager) {
	t.Helper()
	waitFor(t, "connects to settle", func() bool {
		for _, s := range m.Statuses() {
			if s.Status == StateConnecting {
				return false
			}
		}
		return true
	})
}

func names(ts []tool.Tool) []string {
	var out []string
	for _, x := range ts {
		out = append(out, x.Name())
	}
	return out
}

func eventStatuses(bus *event.Bus) []Status {
	var out []Status
	for _, ev := range bus.Snapshot() {
		if ev.Type != event.TypeMCPStatus {
			continue
		}
		var s Status
		if err := json.Unmarshal(ev.Data, &s); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// Requirement 10.11: tools appear as <server>_<tool>, across pages, and calls
// reach the server.
func TestToolsAppearWithServerPrefix(t *testing.T) {
	env := newEnv(t)
	env.tools["alpha"] = []string{"one", "two", "three", "four", "five"}
	env.tools["my.srv"] = []string{"do it"}
	bus := event.New()
	m := New(Options{Publisher: bus, Transport: env.transport})
	defer m.Close()

	m.Apply(map[string]config.MCPServer{"alpha": local(), "my.srv": local()})
	settle(t, m)

	got := names(m.Tools())
	want := []string{"alpha_five", "alpha_four", "alpha_one", "alpha_three", "alpha_two", "my_srv_do_it"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	for _, s := range m.Statuses() {
		if s.Status != StateConnected {
			t.Fatalf("%s status = %+v", s.Name, s)
		}
	}

	var one tool.Tool
	for _, x := range m.Tools() {
		if x.Name() == "alpha_one" {
			one = x
		}
	}
	res, err := one.Run(context.Background(), tool.Call{Input: json.RawMessage(`{"text":"hi"}`)})
	if err != nil || res.IsError || res.Text != "one:hi" {
		t.Fatalf("call = %+v, %v", res, err)
	}
	res, err = one.Run(context.Background(), tool.Call{Input: json.RawMessage(`{"text":"boom"}`)})
	if err != nil || !res.IsError || res.Text != "exploded" {
		t.Fatalf("error call = %+v, %v", res, err)
	}

	// connecting then connected is published for each server.
	seen := map[string][]string{}
	for _, s := range eventStatuses(bus) {
		seen[s.Name] = append(seen[s.Name], s.Status)
	}
	for _, n := range []string{"alpha", "my.srv"} {
		if strings.Join(seen[n], ",") != "connecting,connected" {
			t.Fatalf("events for %s = %v", n, seen[n])
		}
	}
}

// Requirement 10.12: a server that never answers fails after its timeout and
// the other servers stay connected.
func TestConnectTimeoutMarksFailedKeepsOthers(t *testing.T) {
	env := newEnv(t)
	env.tools["good"] = []string{"ping"}
	env.hang["slow"] = true
	bus := event.New()
	m := New(Options{Publisher: bus, Transport: env.transport})
	defer m.Close()

	slow := local()
	slow.Timeout = 1
	start := time.Now()
	m.Apply(map[string]config.MCPServer{"good": local(), "slow": slow})
	settle(t, m)

	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("connect took %s", d)
	}
	if s := status(t, m, "slow"); s.Status != StateFailed || !strings.Contains(s.Error, "timed out") {
		t.Fatalf("slow = %+v", s)
	}
	if s := status(t, m, "good"); s.Status != StateConnected {
		t.Fatalf("good = %+v", s)
	}
	if got := strings.Join(names(m.Tools()), ","); got != "good_ping" {
		t.Fatalf("tools = %s", got)
	}
	var failed bool
	for _, s := range eventStatuses(bus) {
		if s.Name == "slow" && s.Status == StateFailed {
			failed = true
		}
	}
	if !failed {
		t.Fatal("no failed mcp.status event for slow")
	}
}

// Requirement 10.12: a dropped connection marks the server failed, removes
// its tools and leaves other servers alone.
func TestDisconnectMarksFailedKeepsOthers(t *testing.T) {
	env := newEnv(t)
	env.tools["a"] = []string{"x"}
	env.tools["b"] = []string{"y"}
	bus := event.New()
	m := New(Options{Publisher: bus, Transport: env.transport})
	defer m.Close()

	m.Apply(map[string]config.MCPServer{"a": local(), "b": local()})
	settle(t, m)
	if got := strings.Join(names(m.Tools()), ","); got != "a_x,b_y" {
		t.Fatalf("tools = %s", got)
	}

	env.cut("a")
	waitFor(t, "a to fail", func() bool { return status(t, m, "a").Status == StateFailed })

	if s := status(t, m, "a"); !strings.HasPrefix(s.Error, "disconnected") {
		t.Fatalf("a = %+v", s)
	}
	if s := status(t, m, "b"); s.Status != StateConnected {
		t.Fatalf("b = %+v", s)
	}
	if got := strings.Join(names(m.Tools()), ","); got != "b_y" {
		t.Fatalf("tools after disconnect = %s", got)
	}
	var last Status
	for _, s := range eventStatuses(bus) {
		if s.Name == "a" {
			last = s
		}
	}
	if last.Status != StateFailed {
		t.Fatalf("last event for a = %+v", last)
	}
}

// Requirement 10.11: a config change reconnects only the changed server, and
// disabled servers are reported without connecting.
func TestApplyDiffsConfig(t *testing.T) {
	env := newEnv(t)
	env.tools["a"] = []string{"x"}
	env.tools["b"] = []string{"y"}
	m := New(Options{Transport: env.transport})
	defer m.Close()

	off := false
	disabled := local()
	disabled.Enabled = &off
	m.Apply(map[string]config.MCPServer{"a": local(), "b": local(), "c": disabled})
	settle(t, m)
	if s := status(t, m, "c"); s.Status != StateDisabled {
		t.Fatalf("c = %+v", s)
	}

	env.mu.Lock()
	sessA := env.sessions["a"]
	env.mu.Unlock()

	changed := local()
	changed.Env = map[string]string{"K": "v"}
	m.Apply(map[string]config.MCPServer{"a": local(), "b": changed})
	settle(t, m)

	env.mu.Lock()
	same := env.sessions["a"] == sessA
	env.mu.Unlock()
	if !same {
		t.Fatal("unchanged server a was reconnected")
	}
	if len(m.Statuses()) != 2 {
		t.Fatalf("statuses = %+v", m.Statuses())
	}
	if got := strings.Join(names(m.Tools()), ","); got != "a_x,b_y" {
		t.Fatalf("tools = %s", got)
	}
}

func TestWaitReturnsWhileServerConnected(t *testing.T) {
	env := newEnv(t)
	env.tools["alpha"] = []string{"one"}
	m := New(Options{Transport: env.transport})
	defer m.Close()
	m.Apply(map[string]config.MCPServer{"alpha": local()})
	done := make(chan struct{})
	go func() { m.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return while a server is connected")
	}
	if got := status(t, m, "alpha"); got.Status != StateConnected {
		t.Fatalf("status = %+v", got)
	}
}
