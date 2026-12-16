package permission

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
)

// Event types published on the Event_Stream.
const (
	EventRequested = "permission.requested"
	EventReplied   = "permission.replied"
)

// Reply values accepted from clients.
const (
	ReplyAllowOnce   = "allow-once"
	ReplyAllowAlways = "allow-always"
	ReplyReject      = "reject"
)

// Errors returned by Reply. The HTTP layer maps ErrNotFound to 404 and
// ErrBadValue to 400.
var (
	ErrNotFound = errors.New("permission request not found")
	ErrBadValue = errors.New("permission reply must be allow-once, allow-always or reject")
)

// Decision is the outcome of Check.
type Decision int

const (
	// Allowed means the call may run.
	Allowed Decision = iota
	// Denied means configuration forbids the call.
	Denied
	// Rejected means the user rejected the call or the session was aborted
	// while the request was pending.
	Rejected
)

func (d Decision) String() string {
	switch d {
	case Allowed:
		return "allowed"
	case Denied:
		return "denied"
	default:
		return "rejected"
	}
}

// Request is a pending permission request. Its JSON form is the payload of
// the permission.requested event.
type Request struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Tool      string `json:"tool"`
	Target    string `json:"target"`
}

// Replied is the payload of the permission.replied event.
type Replied struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Reply     string `json:"reply"`
}

// Check describes one tool call to decide on.
type Check struct {
	SessionID string
	ProjectID string
	Tool      string
	// Target is the path, command or URL. Empty for tools without a target.
	Target string
	// Command marks Target as a shell command, which changes the pattern
	// remembered by allow-always.
	Command bool
	// Outside forces ask for a path outside the project and the allowed
	// paths, even under an allow rule. A deny rule still denies.
	Outside bool
	// Agent holds the agent's rules; they override the global rules.
	Agent config.Permissions
}

type pending struct {
	req     Request
	project string
	pattern string
	exact   bool
	done    chan string
}

type memKey struct{ project, tool string }

type memEntry struct {
	pattern string
	exact   bool
}

// Manager holds global rules, pending requests and remembered approvals.
type Manager struct {
	bus *event.Bus

	mu      sync.Mutex
	global  config.Permissions
	pending map[string]*pending
	order   []string
	memory  map[memKey][]memEntry
}

// New returns a manager that publishes on bus (which may be nil) and uses
// global as the global rules.
func New(bus *event.Bus, global config.Permissions) *Manager {
	return &Manager{
		bus:     bus,
		global:  global,
		pending: map[string]*pending{},
		memory:  map[memKey][]memEntry{},
	}
}

// SetGlobal replaces the global rules, for example after a config reload.
// Pending requests and remembered approvals are kept.
func (m *Manager) SetGlobal(global config.Permissions) {
	m.mu.Lock()
	m.global = global
	m.mu.Unlock()
}

// rememberPattern is the pattern stored for allow-always: the first command
// word plus "*" for shell commands, the exact target otherwise.
func rememberPattern(c Check) (pattern string, exact bool) {
	if c.Command {
		if f := strings.Fields(c.Target); len(f) > 0 {
			return f[0] + " *", false
		}
	}
	return c.Target, true
}

func (m *Manager) remembered(project, tool, target string) bool {
	for _, e := range m.memory[memKey{project, tool}] {
		if e.exact && e.pattern == target || !e.exact && Match(e.pattern, target) {
			return true
		}
	}
	return false
}

// Check decides one tool call. A deny rule returns Denied. An allow rule or a
// remembered approval returns Allowed without an event. Otherwise it
// publishes permission.requested and blocks until the client replies or ctx
// ends; ctx ending counts as a rejection.
func (m *Manager) Check(ctx context.Context, c Check) Decision {
	m.mu.Lock()
	action := Evaluate(m.global, c.Agent, c.Tool, c.Target)
	if action == config.ActionDeny {
		m.mu.Unlock()
		return Denied
	}
	if m.remembered(c.ProjectID, c.Tool, c.Target) {
		m.mu.Unlock()
		return Allowed
	}
	if action == config.ActionAllow && !c.Outside {
		m.mu.Unlock()
		return Allowed
	}
	if ctx.Err() != nil {
		m.mu.Unlock()
		return Rejected
	}
	p := &pending{
		req:     Request{ID: newID(), SessionID: c.SessionID, Tool: c.Tool, Target: c.Target},
		project: c.ProjectID,
		done:    make(chan string, 1),
	}
	p.pattern, p.exact = rememberPattern(c)
	m.pending[p.req.ID] = p
	m.order = append(m.order, p.req.ID)
	m.mu.Unlock()

	m.publish(EventRequested, p.req)

	select {
	case reply := <-p.done:
		if reply == ReplyReject {
			return Rejected
		}
		return Allowed
	case <-ctx.Done():
		m.mu.Lock()
		if m.take(p.req.ID) == nil {
			// A reply won the race; honour it.
			m.mu.Unlock()
			if <-p.done == ReplyReject {
				return Rejected
			}
			return Allowed
		}
		m.mu.Unlock()
		m.publish(EventReplied, Replied{ID: p.req.ID, SessionID: p.req.SessionID, Reply: ReplyReject})
		return Rejected
	}
}

// take removes a pending request. The caller holds m.mu.
func (m *Manager) take(id string) *pending {
	p, ok := m.pending[id]
	if !ok {
		return nil
	}
	delete(m.pending, id)
	for i, v := range m.order {
		if v == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return p
}

// Reply answers a pending request. An unknown or already answered id returns
// ErrNotFound; a value other than the three replies returns ErrBadValue. In
// both cases nothing changes. The value is checked first.
func (m *Manager) Reply(id, reply string) error {
	switch reply {
	case ReplyAllowOnce, ReplyAllowAlways, ReplyReject:
	default:
		return ErrBadValue
	}
	m.mu.Lock()
	p := m.take(id)
	if p == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	if reply == ReplyAllowAlways {
		k := memKey{p.project, p.req.Tool}
		m.memory[k] = append(m.memory[k], memEntry{p.pattern, p.exact})
	}
	m.mu.Unlock()
	p.done <- reply
	m.publish(EventReplied, Replied{ID: id, SessionID: p.req.SessionID, Reply: reply})
	return nil
}

// Get returns a pending request.
func (m *Manager) Get(id string) (Request, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[id]
	if !ok {
		return Request{}, false
	}
	return p.req, true
}

// List returns the pending requests, oldest first. A non-empty sessionID
// limits the result to that session.
func (m *Manager) List(sessionID string) []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Request, 0, len(m.order))
	for _, id := range m.order {
		if p := m.pending[id]; sessionID == "" || p.req.SessionID == sessionID {
			out = append(out, p.req)
		}
	}
	return out
}

// Remembered lists the allow-always patterns for a project and tool, sorted.
func (m *Manager) Remembered(project, tool string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, e := range m.memory[memKey{project, tool}] {
		out = append(out, e.pattern)
	}
	sort.Strings(out)
	return out
}

func (m *Manager) publish(typ string, v any) {
	if m.bus != nil {
		_, _ = m.bus.PublishJSON(typ, v)
	}
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "per_" + hex.EncodeToString(b[:])
}
