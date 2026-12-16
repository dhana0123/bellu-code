// Package mcp connects to the MCP servers declared in Bellu_Config and
// exposes their tools to the agent loop.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// Server states.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateFailed     = "failed"
	StateDisabled   = "disabled"
)

// Status is the state of one declared server. It is also the data of the
// mcp.status event.
type Status struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Publisher receives Event_Stream messages. *event.Bus satisfies it.
type Publisher interface {
	Publish(typ string, data json.RawMessage) event.Event
}

// TransportFunc builds the transport for a server. The default starts the
// local command or dials the remote URL.
type TransportFunc func(name string, cfg config.MCPServer) (sdk.Transport, error)

// Options configures a Manager.
type Options struct {
	// Publisher receives mcp.status events. May be nil.
	Publisher Publisher
	// Transport overrides how servers are reached. Nil uses stdio for local
	// servers and streamable HTTP for remote ones.
	Transport TransportFunc
	// Dir is the working directory for local servers without a cwd.
	Dir string
}

type entry struct {
	cfg     config.MCPServer
	gen     uint64
	status  Status
	session *sdk.ClientSession
	cancel  context.CancelFunc
	tools   []tool.Tool
}

// Manager owns one connection per enabled server.
type Manager struct {
	opts Options

	mu      sync.Mutex
	servers map[string]*entry
	gen     uint64
	wg      sync.WaitGroup // connect attempts; Wait waits for these
	watch   sync.WaitGroup // per-session watchers; Close waits for these too
}

// New returns a Manager with no servers.
func New(opts Options) *Manager {
	if opts.Transport == nil {
		opts.Transport = func(name string, cfg config.MCPServer) (sdk.Transport, error) {
			return defaultTransport(opts.Dir, cfg)
		}
	}
	return &Manager{opts: opts, servers: map[string]*entry{}}
}

// OnConfig applies the servers of r. Pass it to config.Watcher.Subscribe and
// call it once at startup.
func (m *Manager) OnConfig(r *config.Resolved) {
	if r == nil {
		return
	}
	m.Apply(r.Config.MCP)
}

// Apply makes the running servers match want. Unchanged servers keep their
// connection; changed or removed ones are closed; new or changed enabled ones
// connect in the background. Use Wait to block until connects settle.
func (m *Manager) Apply(want map[string]config.MCPServer) {
	var events []Status
	var starts []*entry
	var startNames []string

	m.mu.Lock()
	for name, e := range m.servers {
		if w, ok := want[name]; !ok || !reflect.DeepEqual(w, e.cfg) {
			m.closeLocked(e)
			delete(m.servers, name)
		}
	}
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := m.servers[name]; ok {
			continue
		}
		cfg := want[name]
		m.gen++
		e := &entry{cfg: cfg, gen: m.gen}
		m.servers[name] = e
		if cfg.Enabled != nil && !*cfg.Enabled {
			e.status = Status{Name: name, Status: StateDisabled}
		} else {
			e.status = Status{Name: name, Status: StateConnecting}
			starts = append(starts, e)
			startNames = append(startNames, name)
		}
		events = append(events, e.status)
	}
	for i, e := range starts {
		ctx, cancel := context.WithCancel(context.Background())
		e.cancel = cancel
		m.wg.Add(1)
		go func(name string, e *entry, gen uint64) {
			defer m.wg.Done()
			m.connect(ctx, name, e, gen)
		}(startNames[i], e, e.gen)
	}
	m.mu.Unlock()

	for _, s := range events {
		m.publish(s)
	}
}

// Wait blocks until every background connect attempt has finished.
func (m *Manager) Wait() { m.wg.Wait() }

// Statuses lists every declared server, sorted by name.
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.servers))
	for _, e := range m.servers {
		out = append(out, e.status)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Tools returns the tools of connected servers only, sorted by name.
func (m *Manager) Tools() []tool.Tool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []tool.Tool
	for _, e := range m.servers {
		if e.status.Status == StateConnected {
			out = append(out, e.tools...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Close disconnects every server.
func (m *Manager) Close() {
	m.mu.Lock()
	for name, e := range m.servers {
		m.closeLocked(e)
		delete(m.servers, name)
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.watch.Wait()
}

func (m *Manager) closeLocked(e *entry) {
	e.gen = 0 // stale goroutines no longer match
	if e.cancel != nil {
		e.cancel()
	}
	if e.session != nil {
		go e.session.Close()
		e.session = nil
	}
	e.tools = nil
}

func timeoutOf(cfg config.MCPServer) time.Duration {
	s := cfg.Timeout
	if s <= 0 {
		s = config.DefaultMCPTimeoutS
	}
	return time.Duration(s) * time.Second
}

func (m *Manager) connect(ctx context.Context, name string, e *entry, gen uint64) {
	session, tools, err := m.dial(ctx, name, e.cfg)

	m.mu.Lock()
	if e.gen != gen {
		m.mu.Unlock()
		if session != nil {
			session.Close()
		}
		return
	}
	var st Status
	if err != nil {
		st = Status{Name: name, Status: StateFailed, Error: err.Error()}
	} else {
		e.session = session
		e.tools = tools
		st = Status{Name: name, Status: StateConnected}
	}
	e.status = st
	m.mu.Unlock()
	m.publish(st)

	if err != nil {
		return
	}
	m.watch.Add(1)
	go func() {
		defer m.watch.Done()
		waitErr := session.Wait()
		m.mu.Lock()
		if e.gen != gen || e.session != session {
			m.mu.Unlock()
			return
		}
		msg := "disconnected"
		if waitErr != nil {
			msg = "disconnected: " + waitErr.Error()
		}
		e.session = nil
		e.tools = nil
		e.status = Status{Name: name, Status: StateFailed, Error: msg}
		st := e.status
		m.mu.Unlock()
		m.publish(st)
	}()
}

// dial connects and lists tools within the configured timeout.
func (m *Manager) dial(parent context.Context, name string, cfg config.MCPServer) (*sdk.ClientSession, []tool.Tool, error) {
	limit := timeoutOf(cfg)
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	tr, err := m.opts.Transport(name, cfg)
	if err != nil {
		return nil, nil, err
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "bellu", Version: "1"}, nil)
	session, err := connectWith(ctx, client, tr)
	if err != nil {
		return nil, nil, timeoutErr(ctx, err, "connect", limit)
	}
	var tools []tool.Tool
	cursor := ""
	for {
		res, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			session.Close()
			return nil, nil, timeoutErr(ctx, err, "list tools", limit)
		}
		for _, t := range res.Tools {
			tools = append(tools, newMCPTool(name, t, session, limit))
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return session, dedupe(tools), nil
}

// connectWith runs Connect so that the timeout is honoured even when the
// transport ignores the context.
func connectWith(ctx context.Context, c *sdk.Client, tr sdk.Transport) (*sdk.ClientSession, error) {
	type result struct {
		s   *sdk.ClientSession
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := c.Connect(ctx, tr, nil)
		ch <- result{s, err}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.s != nil {
				r.s.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func timeoutErr(ctx context.Context, err error, what string, limit time.Duration) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%s timed out after %s", what, limit)
	}
	return fmt.Errorf("%s: %w", what, err)
}

func defaultTransport(dir string, cfg config.MCPServer) (sdk.Transport, error) {
	switch cfg.Type {
	case "local":
		if len(cfg.Command) == 0 {
			return nil, fmt.Errorf("local server has no command")
		}
		cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
		cmd.Dir = dir
		if cfg.Cwd != "" {
			cmd.Dir = cfg.Cwd
		}
		cmd.Env = os.Environ()
		for k, v := range cfg.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		return &sdk.CommandTransport{Command: cmd}, nil
	case "remote":
		hc := http.DefaultClient
		if len(cfg.Headers) > 0 {
			hc = &http.Client{Transport: headerTransport{h: cfg.Headers, next: http.DefaultTransport}}
		}
		return &sdk.StreamableClientTransport{Endpoint: cfg.URL, HTTPClient: hc}, nil
	}
	return nil, fmt.Errorf("unknown server type %q", cfg.Type)
}

type headerTransport struct {
	h    map[string]string
	next http.RoundTripper
}

func (t headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range t.h {
		r.Header.Set(k, v)
	}
	return t.next.RoundTrip(r)
}

func (m *Manager) publish(s Status) {
	if m.opts.Publisher == nil {
		return
	}
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	m.opts.Publisher.Publish(event.TypeMCPStatus, b)
}
