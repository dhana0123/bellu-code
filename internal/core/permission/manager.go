package permission

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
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
	// ReplyAllowProject approves the request and saves an approval of every
	// tool for the request's project, so later calls there run without asking.
	ReplyAllowProject = "allow-project"
	ReplyReject       = "reject"
)

// Errors returned by Reply. The HTTP layer maps ErrNotFound to 404 and
// ErrBadValue to 400.
var (
	ErrNotFound = errors.New("permission request not found")
	ErrBadValue = errors.New("permission reply must be allow-once, allow-always, allow-project or reject")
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
	// Save holds the patterns an allow-always reply stores for the project.
	Save []string `json:"save,omitempty"`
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
	// Command marks Target as a shell line: it is decided per command, and
	// allow-always saves each command's prefix.
	Command bool
	// Outside forces ask for a path outside the project and the allowed
	// paths, even under an allow rule, unless an ExternalDirectory rule
	// allows the path. A deny rule still denies.
	Outside bool
	// Agent holds the agent's rules; they override the global rules.
	Agent config.Permissions
	// Save, when set, replaces the patterns allow-always stores (e.g. the
	// agent id for a subagent call).
	Save []string
	// NoAsk decides without a user: where the rules say ask, the verdict is
	// Rejected with Unasked set and nothing is published. Used for checks
	// that run unattended, like schedule conditions.
	NoAsk bool
}

type pending struct {
	req   Request
	check Check
	done  chan Verdict
}

// Manager holds global rules, pending requests and saved approvals.
type Manager struct {
	bus *event.Bus
	// Hooks fires permission.evaluate after the rules decided a call; its
	// handlers may change the effect. Set it before use; nil fires nothing.
	Hooks *hook.Runner

	mu      sync.Mutex
	global  config.Permissions
	pending map[string]*pending
	order   []string
	rules   RuleStore
	cache   map[string][]Rule // saved rules per project, loaded on first use
}

// New returns a manager that publishes on bus (which may be nil) and uses
// global as the global rules. Saved approvals live in memory until
// SetRuleStore gives it a persistent store.
func New(bus *event.Bus, global config.Permissions) *Manager {
	return &Manager{
		bus:     bus,
		global:  global,
		pending: map[string]*pending{},
		rules:   newMemRules(),
		cache:   map[string][]Rule{},
	}
}

// SetRuleStore makes saved approvals persistent. Call it before use.
func (m *Manager) SetRuleStore(rs RuleStore) {
	if rs == nil {
		return
	}
	m.mu.Lock()
	m.rules = rs
	m.cache = map[string][]Rule{}
	m.mu.Unlock()
}

// SetGlobal replaces the global rules, for example after a config reload.
// Pending requests and saved approvals are kept.
func (m *Manager) SetGlobal(global config.Permissions) {
	m.mu.Lock()
	m.global = global
	m.mu.Unlock()
}

// projectRules returns the saved rules of a project, loading them once. The
// caller holds m.mu. A store failure counts as no saved rules.
func (m *Manager) projectRules(project string) []Rule {
	if rs, ok := m.cache[project]; ok {
		return rs
	}
	rs, err := m.rules.ListRules(context.Background(), project)
	if err != nil {
		return nil
	}
	m.cache[project] = rs
	return rs
}

// Check decides one tool call; see CheckVerdict.
func (m *Manager) Check(ctx context.Context, c Check) Decision {
	return m.CheckVerdict(ctx, c).Decision
}

// CheckVerdict decides one tool call. A deny rule returns Denied. A saved
// approval of the project or an allow rule returns Allowed without an event.
// permission.evaluate handlers then may change that effect (allow, ask,
// deny). Otherwise it publishes permission.requested and blocks until the client
// replies or ctx ends; ctx ending counts as a rejection. A reject reply may
// carry feedback for the model.
func (m *Manager) CheckVerdict(ctx context.Context, c Check) Verdict {
	m.mu.Lock()
	effect := hook.EffectAsk
	action := Evaluate(m.global, c.Agent, c.Tool, c.Target)
	switch {
	case action == config.ActionDeny:
		effect = hook.EffectDeny
	case savedAllows(m.projectRules(c.ProjectID), c):
		effect = hook.EffectAllow
	case action == config.ActionAllow && !(c.Outside && !OutsideAllowed(m.global, c.Agent, c.Target)):
		effect = hook.EffectAllow
	}
	m.mu.Unlock()
	if m.Hooks.Has(hook.PermissionEvaluate) {
		// Handlers run without m.mu; an unknown effect keeps the rules' one.
		got := effect
		_ = m.Hooks.Fire(ctx, &hook.Event{Point: hook.PermissionEvaluate, SessionID: c.SessionID,
			Tool: c.Tool, Target: c.Target, Effect: &got})
		switch got {
		case hook.EffectAllow, hook.EffectAsk, hook.EffectDeny:
			effect = got
		default:
			m.Hooks.Logf("hook %s: unknown effect %q ignored", hook.PermissionEvaluate, got)
		}
	}
	switch effect {
	case hook.EffectDeny:
		return Verdict{Decision: Denied}
	case hook.EffectAllow:
		return Verdict{Decision: Allowed}
	}
	if c.NoAsk {
		return Verdict{Decision: Rejected, Unasked: true}
	}
	if ctx.Err() != nil {
		return Verdict{Decision: Rejected}
	}
	m.mu.Lock()
	p := &pending{
		req:   Request{ID: newID(), SessionID: c.SessionID, Tool: c.Tool, Target: c.Target, Save: savePatterns(c)},
		check: c,
		done:  make(chan Verdict, 1),
	}
	m.pending[p.req.ID] = p
	m.order = append(m.order, p.req.ID)
	m.mu.Unlock()

	m.publish(EventRequested, p.req)

	select {
	case v := <-p.done:
		return v
	case <-ctx.Done():
		m.mu.Lock()
		if m.take(p.req.ID) == nil {
			// A reply won the race; honour it.
			m.mu.Unlock()
			return <-p.done
		}
		m.mu.Unlock()
		m.publish(EventReplied, Replied{ID: p.req.ID, SessionID: p.req.SessionID, Reply: ReplyReject})
		return Verdict{Decision: Rejected}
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

// Reply answers a pending request without feedback; see ReplyWith.
func (m *Manager) Reply(id, reply string) error {
	return m.ReplyWith(id, ReplyInput{Value: reply})
}

type answer struct {
	p     *pending
	reply string
	v     Verdict
}

// ReplyWith answers a pending request. An unknown or already answered id
// returns ErrNotFound; a bad value, or feedback with a non-reject reply or
// longer than MaxFeedback, returns ErrBadValue. In both cases nothing
// changes.
//
// A reject also rejects every other pending request of the same session,
// with the same feedback. An allow-always stores the request's save
// patterns for the project and then approves every other pending request of
// the project that the saved rules now allow. When storing fails the reply
// counts as allow-once and the error is returned after answering.
func (m *Manager) ReplyWith(id string, in ReplyInput) error {
	switch in.Value {
	case ReplyAllowOnce, ReplyAllowAlways, ReplyAllowProject, ReplyReject:
	default:
		return ErrBadValue
	}
	if in.Feedback != "" && (in.Value != ReplyReject || len([]rune(in.Feedback)) > MaxFeedback) {
		return ErrBadValue
	}
	m.mu.Lock()
	p := m.take(id)
	if p == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	var (
		answers []answer
		saved   []Rule
		saveErr error
	)
	switch in.Value {
	case ReplyReject:
		v := Verdict{Decision: Rejected, Feedback: in.Feedback}
		answers = append(answers, answer{p, ReplyReject, v})
		for _, oid := range append([]string(nil), m.order...) {
			if o := m.pending[oid]; o != nil && o.req.SessionID == p.req.SessionID {
				m.take(oid)
				answers = append(answers, answer{o, ReplyReject, v})
			}
		}
	case ReplyAllowAlways, ReplyAllowProject:
		reply := in.Value
		tool, pats := p.req.Tool, p.req.Save
		if in.Value == ReplyAllowProject {
			tool, pats = AnyTool, []string{"*"}
		}
		if len(pats) > 0 {
			project := p.check.ProjectID
			rs, err := m.rules.AddRules(context.Background(), project, tool, pats)
			if err != nil {
				saveErr, reply = err, ReplyAllowOnce
			} else {
				cur := m.projectRules(project)
				for _, r := range rs {
					if !hasRule(cur, r.ID) {
						cur = append(cur, r)
						saved = append(saved, r)
					}
				}
				m.cache[project] = cur
			}
		}
		answers = append(answers, answer{p, reply, Verdict{Decision: Allowed}})
		if saveErr == nil && len(pats) > 0 {
			answers = append(answers, m.releaseAllowed(p.check.ProjectID, reply)...)
		}
	default:
		answers = append(answers, answer{p, in.Value, Verdict{Decision: Allowed}})
	}
	m.mu.Unlock()
	for _, a := range answers {
		a.p.done <- a.v
	}
	for _, r := range saved {
		m.publish(EventRuleSaved, r)
	}
	for _, a := range answers {
		m.publish(EventReplied, Replied{ID: a.p.req.ID, SessionID: a.p.req.SessionID, Reply: a.reply})
	}
	return saveErr
}

// releaseAllowed takes every pending request of the project that the saved
// rules now allow and returns their answers. The caller holds m.mu.
func (m *Manager) releaseAllowed(project, reply string) []answer {
	var out []answer
	rules := m.projectRules(project)
	for _, oid := range append([]string(nil), m.order...) {
		o := m.pending[oid]
		if o == nil || o.check.ProjectID != project {
			continue
		}
		if Evaluate(m.global, o.check.Agent, o.check.Tool, o.check.Target) != config.ActionDeny && savedAllows(rules, o.check) {
			m.take(oid)
			out = append(out, answer{o, reply, Verdict{Decision: Allowed}})
		}
	}
	return out
}

// AllowProject saves an approval of every tool for the project, as an
// allow-project reply does, and approves the project's pending requests it
// now allows. Calling it again keeps the existing rule.
func (m *Manager) AllowProject(projectID string) (Rule, error) {
	if projectID == "" {
		return Rule{}, ErrBadValue
	}
	m.mu.Lock()
	rs, err := m.rules.AddRules(context.Background(), projectID, AnyTool, []string{"*"})
	if err != nil || len(rs) == 0 {
		m.mu.Unlock()
		if err == nil {
			err = errors.New("permission: the project approval was not saved")
		}
		return Rule{}, err
	}
	cur := m.projectRules(projectID)
	isNew := !hasRule(cur, rs[0].ID)
	if isNew {
		m.cache[projectID] = append(cur, rs[0])
	}
	answers := m.releaseAllowed(projectID, ReplyAllowProject)
	m.mu.Unlock()
	for _, a := range answers {
		a.p.done <- a.v
	}
	if isNew {
		m.publish(EventRuleSaved, rs[0])
	}
	for _, a := range answers {
		m.publish(EventReplied, Replied{ID: a.p.req.ID, SessionID: a.p.req.SessionID, Reply: a.reply})
	}
	return rs[0], nil
}

func hasRule(rs []Rule, id string) bool {
	for _, r := range rs {
		if r.ID == id {
			return true
		}
	}
	return false
}

// Rules lists the saved approvals of a project ("" lists every project),
// read from the store.
func (m *Manager) Rules(projectID string) ([]Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs, err := m.rules.ListRules(context.Background(), projectID)
	if err != nil {
		return nil, err
	}
	if projectID != "" {
		m.cache[projectID] = rs
	}
	if rs == nil {
		rs = []Rule{}
	}
	return rs, nil
}

// EditRule changes a saved approval's tool or pattern and applies it at once.
func (m *Manager) EditRule(id string, tool, pattern *string) (Rule, error) {
	m.mu.Lock()
	r, err := m.rules.UpdateRule(context.Background(), id, tool, pattern)
	if err == nil {
		delete(m.cache, r.ProjectID) // reloaded on next use
	}
	m.mu.Unlock()
	if err != nil {
		return Rule{}, err
	}
	m.publish(EventRuleSaved, r)
	return r, nil
}

// Revoke deletes a saved approval; it stops applying at once.
func (m *Manager) Revoke(id string) error {
	m.mu.Lock()
	r, err := m.rules.DeleteRule(context.Background(), id)
	if err == nil {
		delete(m.cache, r.ProjectID)
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.publish(EventRuleRemoved, r)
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

// Remembered lists the saved patterns for a project and tool, sorted.
func (m *Manager) Remembered(project, tool string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, r := range m.projectRules(project) {
		if r.Tool == tool {
			out = append(out, r.Pattern)
		}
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
	return newPrefixedID("per_")
}

func newPrefixedID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}
