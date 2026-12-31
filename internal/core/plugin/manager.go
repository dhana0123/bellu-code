package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	childproc "github.com/dhana0123/bellu-code/internal/proc"
)

// Plugin states.
const (
	StateStarting = "starting"
	StateRunning  = "running"
	StateFailed   = "failed"
	StateDisabled = "disabled"
)

// Timeouts and restart policy.
const (
	InitTimeout  = 10 * time.Second
	HookTimeout  = 5 * time.Second
	StopGrace    = 2 * time.Second
	MaxRestarts  = 5
	RestartReset = 5 * time.Minute // a plugin up this long gets its restart budget back
)

// DefaultToolTimeout bounds one tool call when the config sets none.
const DefaultToolTimeout = 60 * time.Second

// Status is the state of one declared plugin; it is also the data of the
// plugin.status event.
type Status struct {
	Name   string   `json:"name"`
	Status string   `json:"status" jsonschema:"starting, running, failed or disabled"`
	Error  string   `json:"error,omitempty"`
	Tools  []string `json:"tools"`
	Hooks  []string `json:"hooks"`
	// Providers are the model providers the plugin serves; Config lists
	// the config keys its layer sets.
	Providers []string `json:"providers"`
	Config    []string `json:"config"`
	Restarts  int      `json:"restarts"`
}

// Publisher receives Event_Stream messages. *event.Bus satisfies it.
type Publisher interface {
	PublishJSON(typ string, v any) (event.Event, error)
}

// Options configures a Manager.
type Options struct {
	Publisher Publisher
	// Dir is the working folder of plugins without a cwd, and the
	// project_dir sent to them.
	Dir     string
	Version string
	// Logf receives plugin log lines and failures; nil drops them.
	Logf func(format string, args ...any)
	// Backoff is the wait before restart n (from 0); nil uses 1s·2^n up to 60s.
	Backoff func(n int) time.Duration
	// Asker answers permission/ask requests of plugins; nil refuses them.
	Asker Asker
	// Providers is the model provider registry; plugin providers are added
	// to it. Nil turns plugin providers off.
	Providers *provider.Registry
	// OnLayers runs after the config layer of a plugin changed (it started,
	// stopped or sent config/update), so the config can be loaded again.
	OnLayers func()
}

// Asker runs a permission check for a plugin in a session, asking the user
// when the rules say ask. key is <plugin>_<action>.
type Asker interface {
	Ask(ctx context.Context, sessionID, key, target string, save []string) (decision, feedback string, err error)
}

type proc struct {
	name   string
	cfg    config.Plugin
	status Status
	conn   *conn
	cmd    *exec.Cmd
	tools  []tool.Tool
	hooks  []string
	stderr *tail
	stop   context.CancelFunc
	gone   chan struct{} // closed when the supervisor of this proc ends
	// layer is the plugin's config layer while it runs; providers are the
	// provider ids it serves.
	layer     *config.Config
	providers []string
	served    []ProviderSpec
	// skills are the skill folders the plugin declared; workDir is the
	// folder they are relative to.
	skills  []string
	workDir string
	// composer is true when the plugin opted in to composer/status.
	composer bool
}

// Manager starts, watches and stops plugins.
type Manager struct {
	opts Options

	mu    sync.Mutex
	procs map[string]*proc

	smu     sync.Mutex
	streams map[string]*stream // open model streams by request id
}

// New returns a Manager with no plugins.
func New(opts Options) *Manager {
	if opts.Backoff == nil {
		opts.Backoff = func(n int) time.Duration { return min(time.Second<<min(n, 6), time.Minute) }
	}
	return &Manager{opts: opts, procs: map[string]*proc{}, streams: map[string]*stream{}}
}

func (m *Manager) logf(format string, args ...any) {
	if m.opts.Logf != nil {
		m.opts.Logf(format, args...)
	}
}

// OnConfig applies the plugins of r; pass it to config.Watcher.Subscribe.
func (m *Manager) OnConfig(r *config.Resolved) {
	if r != nil {
		m.Apply(r.Config.Plugins)
	}
}

// Apply makes the running plugins match want. Unchanged plugins keep
// running; changed and removed ones stop; new and changed enabled ones start.
func (m *Manager) Apply(want map[string]config.Plugin) {
	var stopped []*proc
	var events []Status
	m.mu.Lock()
	for name, p := range m.procs {
		if w, ok := want[name]; !ok || !reflect.DeepEqual(w, p.cfg) {
			stopped = append(stopped, p)
			delete(m.procs, name)
		}
	}
	names := make([]string, 0, len(want))
	for n := range want {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := m.procs[name]; ok {
			continue
		}
		cfg := want[name]
		p := &proc{name: name, cfg: cfg, gone: make(chan struct{})}
		m.procs[name] = p
		if cfg.Enabled != nil && !*cfg.Enabled {
			p.status = Status{Name: name, Status: StateDisabled, Tools: []string{}, Hooks: []string{}, Providers: []string{}, Config: []string{}}
			close(p.gone)
		} else {
			p.status = Status{Name: name, Status: StateStarting, Tools: []string{}, Hooks: []string{}, Providers: []string{}, Config: []string{}}
			ctx, cancel := context.WithCancel(context.Background())
			p.stop = cancel
			go m.supervise(ctx, p)
		}
		events = append(events, p.status)
	}
	m.mu.Unlock()
	for _, p := range stopped {
		if p.stop != nil {
			p.stop()
		}
		<-p.gone
	}
	for _, s := range events {
		m.publish(s)
	}
}

// Close stops every plugin.
func (m *Manager) Close() { m.Apply(nil) }

// Statuses lists every declared plugin by name.
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.procs))
	for _, p := range m.procs {
		out = append(out, p.status)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// SkillFolders returns the skill folders declared by running plugins, as
// options for skill.Folders, sorted by plugin name.
func (m *Manager) SkillFolders() []skill.FolderOpt {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.procs))
	for name, p := range m.procs {
		if p.status.Status == StateRunning && len(p.skills) > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]skill.FolderOpt, 0, len(names))
	for _, name := range names {
		p := m.procs[name]
		out = append(out, skill.WithPlugin(name, p.workDir, slices.Clone(p.skills)...))
	}
	return out
}

// Tools returns the tools of running plugins, sorted by name.
func (m *Manager) Tools() []tool.Tool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []tool.Tool
	for _, p := range m.procs {
		if p.status.Status == StateRunning {
			out = append(out, p.tools...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (m *Manager) publish(s Status) {
	if m.opts.Publisher != nil {
		_, _ = m.opts.Publisher.PublishJSON(event.TypePluginStatus, s)
	}
}

func (m *Manager) setStatus(p *proc, fn func(*Status)) {
	m.mu.Lock()
	if m.procs[p.name] != p {
		m.mu.Unlock()
		return // removed meanwhile
	}
	fn(&p.status)
	s := p.status
	s.Tools, s.Hooks = slices.Clone(s.Tools), slices.Clone(s.Hooks)
	s.Providers, s.Config = orEmpty(slices.Clone(s.Providers)), orEmpty(slices.Clone(s.Config))
	m.mu.Unlock()
	m.publish(s)
}

// supervise runs p, restarting it after a crash, until ctx ends.
func (m *Manager) supervise(ctx context.Context, p *proc) {
	defer close(p.gone)
	restarts := 0
	for {
		started := time.Now()
		err := m.runOnce(ctx, p)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > RestartReset {
			restarts = 0
		}
		msg := err.Error()
		if t := p.stderr.String(); t != "" {
			msg += ": " + t
		}
		m.logf("plugin %s: %s", p.name, msg)
		if restarts >= MaxRestarts {
			m.setStatus(p, func(s *Status) {
				s.Status, s.Error, s.Tools, s.Hooks = StateFailed, msg+" (gave up after "+fmt.Sprint(MaxRestarts)+" restarts)", []string{}, []string{}
				s.Providers, s.Config = nil, nil
			})
			return
		}
		m.setStatus(p, func(s *Status) {
			s.Status, s.Error, s.Tools, s.Hooks = StateFailed, msg, []string{}, []string{}
			s.Providers, s.Config = nil, nil
		})
		wait := m.opts.Backoff(restarts)
		restarts++
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		m.setStatus(p, func(s *Status) { s.Status, s.Restarts = StateStarting, restarts })
	}
}

// runOnce starts the process, initialises it and waits for it to end.
func (m *Manager) runOnce(ctx context.Context, p *proc) error {
	if len(p.cfg.Command) == 0 {
		return errors.New("no command")
	}
	cmd := exec.Command(p.cfg.Command[0], p.cfg.Command[1:]...)
	cmd.Dir = p.cfg.Cwd
	if cmd.Dir == "" {
		cmd.Dir = m.opts.Dir
	}
	cmd.Env = os.Environ()
	for k, v := range p.cfg.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	// A plain pipe: Wait does not close it, so the reader sees every byte.
	stdout, stdoutW, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout = stdoutW
	p.stderr = &tail{}
	cmd.Stderr = p.stderr
	groupKill(cmd)
	childproc.Hide(cmd)
	err = cmd.Start()
	_ = stdoutW.Close()
	if err != nil {
		_ = stdout.Close()
		return fmt.Errorf("start: %w", err)
	}
	defer stdout.Close()
	exited := make(chan error, 1)
	c := newConn(stdout, stdin, func(method string, params json.RawMessage) {
		switch method {
		case "log":
			var l LogParams
			if json.Unmarshal(params, &l) == nil {
				m.logf("plugin %s [%s]: %s", p.name, l.Level, l.Message)
			}
		case "model/part":
			m.onPart(params)
		case "config/update":
			var u ConfigUpdate
			if json.Unmarshal(params, &u) == nil {
				m.updateLayer(p, u.Config)
			}
		}
	}, m.server(p.name))
	go func() { exited <- cmd.Wait() }()
	stop := func() {
		_ = c.Notify("shutdown", struct{}{})
		_ = stdin.Close()
		select {
		case <-exited:
		case <-time.After(StopGrace):
			killGroup(cmd)
			<-exited
		}
	}

	ictx, cancel := context.WithTimeout(ctx, InitTimeout)
	var init InitializeResult
	err = c.Call(ictx, "initialize", InitializeParams{Protocol: Protocol, Name: p.name, ProjectDir: m.opts.Dir, Version: m.opts.Version}, &init)
	cancel()
	if err != nil {
		stop()
		return fmt.Errorf("initialize: %w", err)
	}
	tools, hooks, err := m.adopt(p, c, init)
	if err == nil {
		err = m.adoptProviders(p, init.Providers)
	}
	var layer config.Config
	if err == nil {
		layer, err = buildLayer(p.name, init.Config, init.Providers)
	}
	if err != nil {
		stop()
		return err
	}
	m.mu.Lock()
	if m.procs[p.name] == p {
		p.conn, p.cmd, p.tools, p.hooks = c, cmd, tools, hooks
		p.layer, p.served = &layer, init.Providers
		p.skills, p.workDir = slices.Clone(init.Skills), cmd.Dir
		p.composer = init.ComposerStatus
		p.providers = nil
		for _, ps := range init.Providers {
			p.providers = append(p.providers, ps.ID)
		}
	}
	m.mu.Unlock()
	m.layersChanged()
	m.setStatus(p, func(s *Status) {
		s.Status, s.Error = StateRunning, ""
		s.Tools, s.Hooks = []string{}, hooks
		s.Providers, s.Config = slices.Clone(p.providers), layerKeys(init.Config, len(init.Providers) > 0)
		for _, t := range tools {
			s.Tools = append(s.Tools, t.Name())
		}
		sort.Strings(s.Tools)
	})
	defer func() {
		m.mu.Lock()
		p.conn, p.tools, p.hooks = nil, nil, nil
		p.layer, p.providers, p.served = nil, nil, nil
		p.skills, p.workDir, p.composer = nil, "", false
		m.mu.Unlock()
		m.layersChanged()
	}()
	select {
	case <-ctx.Done():
		stop()
		return ctx.Err()
	case err := <-exited:
		if err == nil {
			err = errors.New("the plugin exited")
		}
		return fmt.Errorf("exited: %w", err)
	}
}

// adopt checks the initialize answer and builds the plugin's tools.
func (m *Manager) adopt(p *proc, c *conn, init InitializeResult) ([]tool.Tool, []string, error) {
	timeout := DefaultToolTimeout
	if p.cfg.Timeout > 0 {
		timeout = time.Duration(p.cfg.Timeout) * time.Second
	}
	var tools []tool.Tool
	seen := map[string]bool{}
	for _, spec := range init.Tools {
		if spec.Name == "" {
			return nil, nil, errors.New("initialize: a tool has no name")
		}
		t := newPluginTool(p.name, spec, c, timeout)
		if seen[t.Name()] {
			return nil, nil, fmt.Errorf("initialize: tool %q is listed twice", spec.Name)
		}
		seen[t.Name()] = true
		tools = append(tools, t)
	}
	hooks := []string{}
	for _, h := range init.Hooks {
		if !slices.Contains(Points, h) {
			return nil, nil, fmt.Errorf("initialize: unknown hook point %q (known: %s)", h, strings.Join(Points, ", "))
		}
		if h == PointShell && !p.cfg.ShellEnv {
			return nil, nil, fmt.Errorf("initialize: hook point %s changes every shell command; set plugins.%s.shell_env to true to allow it", PointShell, p.name)
		}
		if !slices.Contains(hooks, h) {
			hooks = append(hooks, h)
		}
	}
	return tools, hooks, nil
}

// subscribers returns the connections of running plugins on point, by name.
func (m *Manager) subscribers(point string) []namedConn {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []namedConn
	for name, p := range m.procs {
		if p.conn != nil && slices.Contains(p.hooks, point) {
			out = append(out, namedConn{name, p.conn})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

type namedConn struct {
	name string
	c    *conn
}

// tail keeps the last 2 KiB written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

var _ io.Writer = (*tail)(nil)

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > 2048 {
		t.buf = t.buf[len(t.buf)-2048:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// server answers the requests of plugin name.
func (m *Manager) server(name string) Server {
	return func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case "permission/ask":
			var in AskParams
			if err := json.Unmarshal(params, &in); err != nil {
				return nil, &RPCError{Code: -32602, Message: "bad params: " + err.Error()}
			}
			if in.SessionID == "" || in.Action == "" {
				return nil, &RPCError{Code: -32602, Message: "session_id and action are required"}
			}
			if m.opts.Asker == nil {
				return AskResult{Decision: "deny", Feedback: "permission questions are not available"}, nil
			}
			decision, feedback, err := m.opts.Asker.Ask(ctx, in.SessionID, ToolName(name, in.Action), in.Target, in.Save)
			if err != nil {
				return nil, &RPCError{Code: -32000, Message: err.Error()}
			}
			return AskResult{Decision: decision, Feedback: feedback}, nil
		}
		return nil, &RPCError{Code: -32601, Message: "the host has no method " + method}
	}
}

func (m *Manager) layersChanged() {
	if m.opts.OnLayers != nil {
		m.opts.OnLayers()
	}
}

// updateLayer replaces the config layer of a running plugin. An invalid
// layer is logged and the old one stays.
func (m *Manager) updateLayer(p *proc, raw json.RawMessage) {
	m.mu.Lock()
	served := p.served
	running := p.conn != nil
	m.mu.Unlock()
	if !running {
		return
	}
	layer, err := buildLayer(p.name, raw, served)
	if err != nil {
		m.logf("plugin %s: config/update ignored: %v", p.name, err)
		return
	}
	m.mu.Lock()
	p.layer = &layer
	m.mu.Unlock()
	m.setStatus(p, func(s *Status) { s.Config = layerKeys(raw, len(served) > 0) })
	m.layersChanged()
}

// layerKeys lists the top-level keys of a config layer, sorted; withProviders
// adds providers for the providers a plugin serves.
func layerKeys(raw json.RawMessage, withProviders bool) []string {
	var top map[string]json.RawMessage
	_ = json.Unmarshal(raw, &top)
	keys := []string{}
	for k := range top {
		keys = append(keys, k)
	}
	if withProviders && !slices.Contains(keys, "providers") {
		keys = append(keys, "providers")
	}
	sort.Strings(keys)
	return keys
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// adoptProviders registers the providers a plugin serves. An id taken by a
// built-in provider or served by another running plugin fails the start.
func (m *Manager) adoptProviders(p *proc, specs []ProviderSpec) error {
	if len(specs) == 0 {
		return nil
	}
	if m.opts.Providers == nil {
		return errors.New("initialize: plugin providers are not available on this server")
	}
	if err := checkProviders(specs); err != nil {
		return err
	}
	for _, s := range specs {
		m.mu.Lock()
		for name, other := range m.procs {
			if other != p && contains(other.providers, s.ID) {
				m.mu.Unlock()
				return fmt.Errorf("initialize: provider %q is already served by plugin %s", s.ID, name)
			}
		}
		m.mu.Unlock()
		if existing, ok := m.opts.Providers.Get(s.ID); ok {
			if _, mine := existing.(*pluginProvider); !mine {
				return fmt.Errorf("initialize: provider id %q is taken by a built-in provider", s.ID)
			}
			continue
		}
		if err := m.opts.Providers.Register(&pluginProvider{m: m, id: s.ID}); err != nil {
			return fmt.Errorf("initialize: %v", err)
		}
	}
	return nil
}
