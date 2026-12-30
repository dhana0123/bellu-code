package store

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Limits and timings of the pure helpers.
const (
	MaxTitleRunes       = 200
	InterruptWindowMS   = 2000
	LoginPollIntervalMS = 2000
	LoginTimeoutMS      = 10 * 60 * 1000
	// ContextPlaceholder replaces the context percentage when the Core reports
	// no context limit or no usage (13.2).
	ContextPlaceholder = "--%"
)

// ---- prompt queue (8.13) ----

// UpsertPermission appends p to the FIFO queue, or replaces the entry with the
// same request id in place (a reload replaces a shown prompt). replaced tells
// which happened. The input slice is not modified.
func UpsertPermission(list []wire.PermissionRequest, p wire.PermissionRequest) (out []wire.PermissionRequest, replaced bool) {
	out = append([]wire.PermissionRequest(nil), list...)
	for i := range out {
		if out[i].ID == p.ID {
			out[i] = p
			return out, true
		}
	}
	return append(out, p), false
}

// UpsertQuestion is UpsertPermission for question requests.
func UpsertQuestion(list []wire.QuestionRequest, q wire.QuestionRequest) (out []wire.QuestionRequest, replaced bool) {
	out = append([]wire.QuestionRequest(nil), list...)
	for i := range out {
		if out[i].ID == q.ID {
			out[i] = q
			return out, true
		}
	}
	return append(out, q), false
}

// PendingCounts is the number of pending permission and question requests per
// session, the source of the pending badge. Sessions with none are absent.
func PendingCounts(p PromptQueues) map[string]int {
	out := map[string]int{}
	for _, r := range p.Permissions {
		out[r.SessionID]++
	}
	for _, r := range p.Questions {
		out[r.SessionID]++
	}
	return out
}

// ---- toasts (13.7, 13.8) ----

// ErrorToastText truncates a session.error text to MaxErrorToastLen runes.
func ErrorToastText(text string) string { return truncateRunes(text, MaxErrorToastLen) }

// AddToast appends t and enforces MaxToasts by dropping the oldest non-error
// toast first. Error toasts are dropped only when every toast is an error.
func AddToast(list []Toast, t Toast) []Toast {
	out := append(append([]Toast(nil), list...), t)
	for len(out) > MaxToasts {
		drop := 0
		for i, x := range out {
			if x.Level != ToastError {
				drop = i
				break
			}
		}
		out = append(out[:drop:drop], out[drop+1:]...)
	}
	return out
}

// ExpireToasts removes non-error toasts whose ExpiresAt is set and not after
// now (unix milliseconds). Error toasts are never removed.
func ExpireToasts(list []Toast, now int64) []Toast {
	out := make([]Toast, 0, len(list))
	for _, t := range list {
		if t.Level != ToastError && t.ExpiresAt > 0 && t.ExpiresAt <= now {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ---- notifications (13.10) ----

// ShouldNotify reports whether a bell or desktop notification fires for an
// event: only when the user enabled notifications and the terminal is unfocused.
func ShouldNotify(enabled, focused bool) bool { return enabled && !focused }

// Keys of the tui.notifications preference, one per kind of event.
const (
	NotifyTurnDone     = "turn_done"
	NotifyPermission   = "permission"
	NotifyQuestion     = "question"
	NotifyError        = "error"
	NotifySubagentDone = "subagent_done"
)

// AttentionRaised reports whether an event of the kind raises its notification
// and sound: the user enabled the kind and the focus state matches
// `tui.attention.when` (Requirements 21.154 and 21.155). With the default
// `blurred` this is ShouldNotify.
func AttentionRaised(s State, kind string) bool {
	return s.Prefs.Notifications[kind] && s.Prefs.Attention().Matches(s.Focused)
}

// SoundEvent is the name of the attention sound of a notification kind.
func SoundEvent(kind string) string {
	if kind == NotifyTurnDone {
		return "done"
	}
	return kind
}

// notifyEffects returns the terminal notification of an event, and its sound
// when `tui.attention.sound` is on, or nothing when the user did not enable
// that kind or the focus state does not match `tui.attention.when` (13.10,
// 21.154, 21.155).
func notifyEffects(s State, kind, title, body string) []Effect {
	if !AttentionRaised(s, kind) {
		return nil
	}
	effs := []Effect{NewEffect(EffNotify, "title", title, "body", body)}
	if a := s.Prefs.Attention(); a.Sound {
		effs = append(effs, NewEffect(EffSound, "event", SoundEvent(kind),
			"volume", strconv.FormatFloat(a.Volume, 'f', -1, 64)))
	}
	return effs
}

// ---- agent, model and effort cycling (6.1, 6.2, 6.7, 6.8, 6.14) ----

// CycleAgent returns the next (dir > 0) or previous (dir < 0) agent name in
// Core order, wrapping at both ends. With fewer than 2 agents, or dir == 0,
// the active agent is returned unchanged. An unknown active agent moves to the
// first (next) or last (previous) entry.
func CycleAgent(agents []wire.AgentEntry, active string, dir int) string {
	if len(agents) < 2 || dir == 0 {
		return active
	}
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name
	}
	return names[cycleIndex(indexOf(names, active), len(names), dir)]
}

// CycleRecentModel returns the next model of the recent list, wrapping from
// the last to the first. ok is false, with current returned, when the list
// holds fewer than 2 models (the caller shows the "no other recent model"
// notice).
func CycleRecentModel(recent []wire.ModelRef, current wire.ModelRef) (next wire.ModelRef, ok bool) {
	return CycleRecentModelDir(recent, current, 1)
}

// CycleRecentModelDir is CycleRecentModel in either direction: dir > 0 moves
// to the next entry, dir < 0 to the previous one, both wrapping.
func CycleRecentModelDir(recent []wire.ModelRef, current wire.ModelRef, dir int) (next wire.ModelRef, ok bool) {
	if len(recent) < 2 || dir == 0 {
		return current, false
	}
	idx := -1
	for i, m := range recent {
		if m == current {
			idx = i
			break
		}
	}
	return recent[cycleIndex(idx, len(recent), dir)], true
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

// cycleIndex moves from idx (-1 when unknown) by dir with wrap-around.
func cycleIndex(idx, n, dir int) int {
	if idx < 0 {
		if dir > 0 {
			return 0
		}
		return n - 1
	}
	if dir > 0 {
		return (idx + 1) % n
	}
	return (idx - 1 + n) % n
}

// EffortScale is the order of known effort levels, lowest first. It places a
// current level that the selected model does not list.
var EffortScale = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// EffortFallback is the result of NearestEffort.
type EffortFallback struct {
	Level   string
	Changed bool
	// Notice names the previous and the new level; empty when unchanged.
	Notice string
}

// NearestEffort keeps current when the model supports it. Otherwise it picks
// the supported level nearest to current on EffortScale, the lower level on a
// tie, and returns a notice naming both. Supported levels outside the scale
// are ranked by their listed position after the scale. With no supported
// levels, or an empty current level, nothing changes.
func NearestEffort(supported []string, current string) EffortFallback {
	keep := EffortFallback{Level: current}
	if len(supported) == 0 || current == "" || indexOf(supported, current) >= 0 {
		return keep
	}
	rank := func(l string) int {
		if i := indexOf(EffortScale, l); i >= 0 {
			return i
		}
		return -1
	}
	cur := rank(current)
	if cur < 0 {
		// Unknown current level: use the first supported level.
		return effortChange(current, supported[0])
	}
	best, bestDist, bestRank := "", 0, 0
	for _, l := range supported {
		r := rank(l)
		if r < 0 {
			continue
		}
		d := r - cur
		if d < 0 {
			d = -d
		}
		if best == "" || d < bestDist || (d == bestDist && r < bestRank) {
			best, bestDist, bestRank = l, d, r
		}
	}
	if best == "" {
		best = supported[0]
	}
	return effortChange(current, best)
}

func effortChange(old, next string) EffortFallback {
	return EffortFallback{Level: next, Changed: true, Notice: fmt.Sprintf("Effort %q is not supported by this model; using %q", old, next)}
}

// ---- session title (9.5, 9.6) ----

// Title errors.
var (
	ErrTitleEmpty   = errors.New("title is empty")
	ErrTitleTooLong = errors.New("title is longer than 200 characters")
)

// ValidateTitle trims the title and checks it holds 1 to MaxTitleRunes characters.
func ValidateTitle(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	switch n := utf8.RuneCountInString(t); {
	case n == 0:
		return "", ErrTitleEmpty
	case n > MaxTitleRunes:
		return "", ErrTitleTooLong
	}
	return t, nil
}

// ---- interrupt (9.16, 9.17) ----

// InterruptAction is what an interrupt key press does.
type InterruptAction int

const (
	InterruptNone    InterruptAction = iota // session not busy: no action
	InterruptRequest                        // first press: call interrupt, show pending indicator
	InterruptConfirm                        // second press within 2 s: confirm the stop
)

// InterruptState remembers the last accepted first press. At is unix
// milliseconds; Armed is false when no first press is outstanding.
type InterruptState struct {
	At    int64
	Armed bool
}

// InterruptPress applies one press at now. A press on a non-busy session does
// nothing and disarms. A press within InterruptWindowMS of the armed first
// press confirms and disarms; any other press requests and arms.
func InterruptPress(st InterruptState, busy bool, now int64) (InterruptState, InterruptAction) {
	if !busy {
		return InterruptState{}, InterruptNone
	}
	if st.Armed && now >= st.At && now-st.At <= InterruptWindowMS {
		return InterruptState{}, InterruptConfirm
	}
	return InterruptState{At: now, Armed: true}, InterruptRequest
}

// ---- child-session navigation (9.20) ----

// SessionNode is a session of the Core session tree.
type SessionNode struct {
	ID          string
	ParentID    string
	TimeCreated int64
}

// SessionNodes builds the tree nodes from the session list. Creation time comes
// from the loaded session metadata when known; ties keep list order.
func SessionNodes(s State) []SessionNode {
	out := make([]SessionNode, 0, len(s.SessionList))
	for _, x := range s.SessionList {
		n := SessionNode{ID: x.ID, ParentID: x.ParentID}
		if ss := s.Sessions[x.ID]; ss != nil {
			n.TimeCreated = ss.Meta.TimeCreated
		}
		out = append(out, n)
	}
	return out
}

// ChildNav returns the session to open for the next (dir > 0) or previous
// (dir < 0) navigation: within the tree of the current session, the root comes
// first, followed by its descendants depth-first with siblings in creation
// order. At either end, or for an unknown current session, current is returned.
func ChildNav(nodes []SessionNode, current string, dir int) string {
	if dir == 0 {
		return current
	}
	byID := map[string]SessionNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	cur, ok := byID[current]
	if !ok {
		return current
	}
	root := cur
	for seen := 0; root.ParentID != "" && seen <= len(nodes); seen++ {
		p, ok := byID[root.ParentID]
		if !ok {
			break
		}
		root = p
	}
	kids := map[string][]SessionNode{}
	for _, n := range nodes {
		if n.ParentID != "" {
			kids[n.ParentID] = append(kids[n.ParentID], n)
		}
	}
	for _, k := range kids {
		sort.SliceStable(k, func(i, j int) bool { return k[i].TimeCreated < k[j].TimeCreated })
	}
	var seq []string
	visited := map[string]bool{}
	var walk func(n SessionNode)
	walk = func(n SessionNode) {
		if visited[n.ID] {
			return
		}
		visited[n.ID] = true
		seq = append(seq, n.ID)
		for _, c := range kids[n.ID] {
			walk(c)
		}
	}
	walk(root)
	i := indexOf(seq, current)
	if i < 0 {
		return current
	}
	j := i + 1
	if dir < 0 {
		j = i - 1
	}
	if j < 0 || j >= len(seq) {
		return current
	}
	return seq[j]
}

// ---- provider login polling (11.5, 11.6, 11.7) ----

// LoginStatus is the Core's answer to a login poll.
type LoginStatus string

const (
	LoginPending  LoginStatus = "pending"
	LoginComplete LoginStatus = "complete"
	LoginFailed   LoginStatus = "failed"
)

// LoginDecision is what the poller does after a step.
type LoginDecision int

const (
	LoginContinue LoginDecision = iota // schedule the next poll in LoginPollIntervalMS
	LoginDone                          // completed: close prompt, mark connected, refresh models
	LoginFail                          // failed: show reason, offer retry
	LoginCancel                        // cancelled by the user: show reason, offer retry
	LoginTimeout                       // 10 minutes elapsed: show reason, offer retry
)

// LoginPollStep decides the next step from the user's cancel flag, the last
// Core status and the time elapsed since the login started (milliseconds).
// Precedence: cancel, complete, failed, timeout, continue.
func LoginPollStep(cancelled bool, status LoginStatus, elapsedMS int64) LoginDecision {
	switch {
	case cancelled:
		return LoginCancel
	case status == LoginComplete:
		return LoginDone
	case status == LoginFailed:
		return LoginFail
	case elapsedMS >= LoginTimeoutMS:
		return LoginTimeout
	}
	return LoginContinue
}

// ---- question answers (8.9) ----

// ErrAnswerRequired is returned for a question answer with nothing in it.
var ErrAnswerRequired = errors.New("an answer is required")

// ValidateAnswer rejects an answer with no selected option and a blank
// free-text value.
func ValidateAnswer(selected []string, text string) error {
	if len(selected) == 0 && strings.TrimSpace(text) == "" {
		return ErrAnswerRequired
	}
	return nil
}

// ---- context percentage and status strip (9.21, 13.1, 13.2) ----

// ContextPercentOf is clamp(round(used/limit*100), 0, 100). ok is false when
// the limit or the usage is unknown (limit <= 0 or used < 0).
func ContextPercentOf(used, limit int64) (pct int, ok bool) {
	if limit <= 0 || used < 0 {
		return 0, false
	}
	p := (used*200 + limit) / (2 * limit) // round half up in integers
	if p > 100 {
		p = 100
	}
	return int(p), true
}

// StatusStrip is the data of the Session_View status strip.
type StatusStrip struct {
	Agent      string // idle, busy, waiting for permission, waiting for answer, error
	Connection string // connected, reconnecting
	ContextPct int
	HasContext bool
}

// ContextText is "NN%" or the placeholder.
func (t StatusStrip) ContextText() string {
	if !t.HasContext {
		return ContextPlaceholder
	}
	return fmt.Sprintf("%d%%", t.ContextPct)
}

// String renders the strip as "agent · connection · context".
func (t StatusStrip) String() string {
	return t.Agent + " · " + t.Connection + " · " + t.ContextText()
}

// StatusStripOf derives the strip for a session from the state.
func StatusStripOf(s State, sessionID string) StatusStrip {
	t := StatusStrip{Agent: agentLabel(s.SessionStatus(sessionID)), Connection: "reconnecting"}
	if s.Conn == ConnConnected {
		t.Connection = "connected"
	}
	t.ContextPct, t.HasContext = s.contextUsage(sessionID)
	return t
}

func agentLabel(a AgentState) string {
	switch a {
	case AgentWaitingPermission:
		return "waiting for permission"
	case AgentWaitingAnswer:
		return "waiting for answer"
	case "":
		return string(AgentIdle)
	}
	return string(a)
}

func (s State) contextUsage(sessionID string) (int, bool) {
	ss := s.Sessions[sessionID]
	if ss == nil {
		return 0, false
	}
	ref := s.Selection.Model
	if ss.Meta.Model != nil {
		ref = *ss.Meta.Model
	}
	for _, m := range s.Models.Models {
		if m.ProviderID == ref.ProviderID && m.ModelID == ref.ModelID {
			return ContextPercentOf(ss.Meta.TokensInput, int64(m.ContextLimit))
		}
	}
	return 0, false
}
