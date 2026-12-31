// Package mcp connects to the MCP servers declared in Bellu_Config and
// exposes their tools to the agent loop.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/proc"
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
	// Tools is the number of tools of a connected server, 0 otherwise.
	Tools int `json:"tools"`
	// Auth is AuthNone, AuthRequired or AuthAuthorized.
	Auth string `json:"auth" jsonschema:"none, required or authorized"`
}

// Auth states.
const (
	AuthNone       = "none"
	AuthRequired   = "required"
	AuthAuthorized = "authorized"
)

// unauthorizedText is the error shown when a server answers HTTP 401. It
// never includes the response body.
const unauthorizedText = "authentication required (HTTP 401)"

// errUnauthorized marks a connect that failed with HTTP 401.
var errUnauthorized = errors.New("unauthorized")

// unauthorizedReporter is implemented by transports that saw an HTTP 401.
type unauthorizedReporter interface{ Unauthorized() bool }

func withAuth(s Status) Status {
	if s.Auth == "" {
		s.Auth = AuthNone
	}
	return s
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
	// OAuth, when set, supplies bearer tokens to remote servers that have an
	// OAuth record.
	OAuth *OAuth
}

type entry struct {
	cfg     config.MCPServer
	gen     uint64
	status  Status
	session *sdk.ClientSession
	cancel  context.CancelFunc
	tools   []tool.Tool
	// resources is true when the connected server lists at least one resource.
	resources bool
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
			return defaultTransport(opts.Dir, name, opts.OAuth, cfg)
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
			e.status = withAuth(Status{Name: name, Status: StateDisabled})
		} else {
			e.status = withAuth(Status{Name: name, Status: StateConnecting})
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
		st := withAuth(e.status)
		st.Tools = 0
		if st.Status == StateConnected {
			st.Tools = len(e.tools)
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Reconnect retries a failed server. It returns an error for an unknown or
// disabled server and does nothing for one that is connected or connecting.
func (m *Manager) Reconnect(name string) error {
	m.mu.Lock()
	e, ok := m.servers[name]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("unknown mcp server %q", name)
	}
	if e.status.Status == StateDisabled {
		m.mu.Unlock()
		return fmt.Errorf("mcp server %q is disabled", name)
	}
	if e.status.Status != StateFailed {
		m.mu.Unlock()
		return nil
	}
	m.closeLocked(e)
	m.gen++
	e.gen = m.gen
	e.status = withAuth(Status{Name: name, Status: StateConnecting, Auth: e.status.Auth})
	st := e.status
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	m.wg.Add(1)
	go func(gen uint64) {
		defer m.wg.Done()
		m.connect(ctx, name, e, gen)
	}(e.gen)
	m.mu.Unlock()
	m.publish(st)
	return nil
}

// MarkAuthRequired sets the auth state of server name to required (its OAuth
// record was removed) and publishes the new status. Unknown names are ignored.
func (m *Manager) MarkAuthRequired(name string) {
	m.mu.Lock()
	e, ok := m.servers[name]
	if !ok {
		m.mu.Unlock()
		return
	}
	e.status.Auth = AuthRequired
	st := withAuth(e.status)
	m.mu.Unlock()
	m.publish(st)
}

// Tools returns the tools of connected servers only, sorted by name, plus
// mcp_resource_read while a connected server lists resources.
func (m *Manager) Tools() []tool.Tool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []tool.Tool
	anyResources := false
	for _, e := range m.servers {
		if e.status.Status == StateConnected {
			out = append(out, e.tools...)
			anyResources = anyResources || e.resources
		}
	}
	if anyResources {
		out = append(out, newResourceReadTool(m))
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
	unauth := errors.Is(err, errUnauthorized)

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
		st = Status{Name: name, Status: StateFailed, Error: err.Error(), Auth: AuthNone}
		if unauth {
			st.Error = unauthorizedText
			st.Auth = AuthRequired
		}
	} else {
		e.session = session
		e.tools = tools
		e.resources = listsResources(ctx, session, timeoutOf(e.cfg))
		st = Status{Name: name, Status: StateConnected, Tools: len(tools), Auth: e.status.Auth}
		if e.cfg.Type == "remote" && st.Auth == AuthRequired {
			st.Auth = AuthAuthorized
		}
	}
	st = withAuth(st)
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
		e.resources = false
		e.status = withAuth(Status{Name: name, Status: StateFailed, Error: msg, Auth: e.status.Auth})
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
		if unauthorizedSeen(tr) {
			return nil, nil, errUnauthorized
		}
		return nil, nil, timeoutErr(ctx, err, "connect", limit)
	}
	var tools []tool.Tool
	cursor := ""
	for {
		res, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			session.Close()
			if unauthorizedSeen(tr) {
				return nil, nil, errUnauthorized
			}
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

func defaultTransport(dir, name string, oauth *OAuth, cfg config.MCPServer) (sdk.Transport, error) {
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
		proc.Hide(cmd)
		return &sdk.CommandTransport{Command: cmd}, nil
	case "remote":
		var next http.RoundTripper = http.DefaultTransport
		if len(cfg.Headers) > 0 {
			next = headerTransport{h: cfg.Headers, next: next}
		}
		tr := &trackedTransport{}
		if oauth != nil {
			next = bearerTransport{oauth: oauth, name: name, next: next, flag: &tr.unauth}
		}
		tr.StreamableClientTransport = sdk.StreamableClientTransport{Endpoint: cfg.URL,
			HTTPClient: &http.Client{Transport: &statusTracker{next: next, flag: &tr.unauth}}}
		return tr, nil
	}
	return nil, fmt.Errorf("unknown server type %q", cfg.Type)
}

func unauthorizedSeen(tr sdk.Transport) bool {
	u, ok := tr.(unauthorizedReporter)
	return ok && u.Unauthorized()
}

// trackedTransport is the streamable transport plus a record of HTTP 401.
type trackedTransport struct {
	sdk.StreamableClientTransport
	unauth atomic.Bool
}

func (t *trackedTransport) Unauthorized() bool { return t.unauth.Load() }

type statusTracker struct {
	next http.RoundTripper
	flag *atomic.Bool
}

func (t *statusTracker) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if resp != nil && resp.StatusCode == http.StatusUnauthorized {
		t.flag.Store(true)
	}
	return resp, err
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
