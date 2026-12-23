package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// SubagentHost runs the subagent tool's subagents. A call creates a child
// session linked to the parent, or continues an existing child, runs the
// child's Runner and returns the child's final text. It implements
// tool.SubagentRunner. Child runners take no session claim: the parent's
// claim covers them.
type SubagentHost struct {
	Store    *session.Store
	Bus      *event.Bus
	Provider provider.Provider
	// Tools is the executor the child uses; it should run the same tools as
	// the parent.
	Tools ToolExecutor
	// Config returns the current config; it selects the subagents and gives
	// runtime.subagent_depth.
	Config func() config.Config
	// Models resolves the child's model before each step. Nil uses the
	// child's stored model as is.
	Models       ModelResolver
	ContextLimit int
	OutputLimit  int
	Instructions func() []InstructionFile
	Environment  func() Environment
	Coalesce     time.Duration
	MaxRetries   *int
	Clock        Clock
	Compaction   *CompactionSettings
	// Hooks fires the prompt, retry and session.idle hooks of child
	// sessions; nil fires nothing.
	Hooks *hook.Runner
	// Notify delivers the result of a background run to the parent
	// session's Inbox. Nil drops it; the parent can still read the child.
	// notice describes the outcome for the timeline.
	Notify func(ctx context.Context, parentID, text string, notice session.Notice) error
	// Instance is the claim id of this process. A background child takes
	// claims with it, so a restart resumes its turn like a top-level one.
	Instance string

	mu      sync.Mutex
	runners map[string]*Runner          // by child session id
	bg      map[string]*backgroundChild // running background children by child id
}

// backgroundChild is a child session started with background set.
type backgroundChild struct {
	parentID string
	agent    string
	runner   *Runner
	stopped  bool // stopped with its parent: no result is delivered
}

var _ tool.SubagentRunner = (*SubagentHost)(nil)

// subagentIntro opens the first prompt of a new child session.
const subagentIntro = "You run as a subagent: another session handed you the work below, and your final response goes back to that session, not to the user."

func (s *SubagentHost) config() config.Config {
	if s.Config != nil {
		return s.Config()
	}
	return config.Config{}
}

// Subagents lists the agents a subagent call may name. An agent whose
// required tool is not on offer (seek without the knowledge graph) is left
// out.
func (s *SubagentHost) Subagents() []tool.SubagentInfo {
	var out []tool.SubagentInfo
	for _, a := range Subagents(s.config()) {
		if s.usable(a) {
			out = append(out, tool.SubagentInfo{Name: a.Name, Description: a.Description})
		}
	}
	return out
}

// usable reports whether the agent's required tool is on offer. It reads tool
// names only: Specs builds every description, including the subagent tool's,
// whose description lists these agents and so calls usable again; reading
// Specs here recursed until the stack overflowed.
func (s *SubagentHost) usable(a Agent) bool {
	if a.Requires == "" {
		return true
	}
	if s.Tools == nil {
		return false
	}
	if n, ok := s.Tools.(ToolNamer); ok {
		for _, name := range n.Names() {
			if name == a.Requires {
				return true
			}
		}
		return false
	}
	for _, spec := range s.Tools.Specs() {
		if spec.Name == a.Requires {
			return true
		}
	}
	return false
}

// runner returns the Runner of a child session, creating it on first use,
// so a follow-up reaches the Inbox of the Runner that may still be busy.
func (s *SubagentHost) runner(childID string, background bool) *Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.runners[childID]; ok {
		return r
	}
	if s.runners == nil {
		s.runners = map[string]*Runner{}
	}
	d := Deps{
		Store: s.Store, Bus: s.Bus, SessionID: childID, Provider: s.Provider,
		Tools: s.Tools, Instructions: s.Instructions, Environment: s.Environment, Coalesce: s.Coalesce,
		MaxRetries: s.MaxRetries, Clock: s.Clock, Compaction: s.Compaction, Hooks: s.Hooks,
	}
	if background {
		// No parent turn covers a background child, so it claims itself.
		d.Instance = s.Instance
	}
	r := NewRunner(d)
	s.runners[childID] = r
	return r
}

// Depth returns the number of ancestors of a session.
func Depth(ctx context.Context, store *session.Store, sessionID string) (int, error) {
	n := 0
	seen := map[string]bool{sessionID: true}
	for {
		ses, err := store.GetSession(ctx, sessionID)
		if err != nil {
			return 0, err
		}
		if ses.ParentID == "" || seen[ses.ParentID] {
			return n, nil
		}
		n++
		seen[ses.ParentID] = true
		sessionID = ses.ParentID
	}
}

func splitRef(model string) *session.ModelRef {
	i := strings.IndexByte(model, '/')
	if i <= 0 || i == len(model)-1 {
		return nil
	}
	return &session.ModelRef{ProviderID: model[:i], ModelID: model[i+1:]}
}

func refString(m *session.ModelRef) string {
	if m == nil || m.ProviderID == "" || m.ModelID == "" {
		return ""
	}
	return m.ProviderID + "/" + m.ModelID
}

// RunSubagent runs one subagent call to the end of the child's turn. A call
// with SessionID adds the prompt to that child's Inbox (delivery steer)
// instead of creating a session. Cancelling ctx aborts the child turn and
// waits for it to settle. Calls it does not run fail with a tool.Refusal.
func (s *SubagentHost) RunSubagent(ctx context.Context, req tool.SubagentRequest) (tool.SubagentResult, error) {
	cfg := s.config()
	ag, ok := Agents(cfg)[req.Agent]
	if !ok {
		var names []string
		for _, a := range Subagents(cfg) {
			names = append(names, a.Name)
		}
		return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Unknown agent %q. Agents: %s", req.Agent, strings.Join(names, ", ")))
	}
	if ag.Mode == ModePrimary {
		return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Agent %s cannot run as a subagent", ag.Name))
	}
	if !s.usable(ag) {
		return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Agent %s needs the %s tool, which is not available on this server", ag.Name, ag.Requires))
	}
	if req.Model != "" && splitRef(req.Model) == nil {
		return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Model %q must have the form provider/model", req.Model))
	}
	parent, err := s.Store.GetSession(ctx, req.ParentSessionID)
	if err != nil {
		return tool.SubagentResult{}, err
	}
	depth, err := Depth(ctx, s.Store, parent.ID)
	if err != nil {
		return tool.SubagentResult{}, err
	}
	if limit := cfg.SubagentDepth(); depth >= limit {
		if limit <= 0 {
			return tool.SubagentResult{}, tool.Refusal("Subagents are turned off: the depth limit is 0 (runtime.subagent_depth).")
		}
		return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Subagents cannot start more subagents here: the depth limit is %d (runtime.subagent_depth).", limit))
	}

	var child session.Session
	text := req.Prompt
	if req.SessionID != "" {
		child, err = s.Store.GetSession(ctx, req.SessionID)
		if errors.Is(err, session.ErrNotFound) || (err == nil && child.ParentID != parent.ID) {
			return tool.SubagentResult{}, tool.Refusal(fmt.Sprintf("Session %s is not a subagent session of this session", req.SessionID))
		}
		if err != nil {
			return tool.SubagentResult{}, err
		}
		if req.Model != "" {
			if child, err = s.Store.SetSessionModel(ctx, child.ID, splitRef(req.Model)); err != nil {
				return tool.SubagentResult{}, err
			}
		}
	} else {
		// The child stores the call's model, else the agent's, else the
		// parent's; without any it resolves per step like any session.
		model := req.Model
		if model == "" {
			model = ag.Model
		}
		if model == "" {
			model = refString(parent.Model)
		}
		in := session.CreateSession{ProjectID: parent.ProjectID, ParentID: parent.ID, Agent: ag.Name, Model: splitRef(model)}
		if title := strings.TrimSpace(req.Description); title != "" {
			t := fmt.Sprintf("%s (@%s subagent)", title, ag.Name)
			if v, err := session.ValidateTitle(t); err == nil {
				in.Title = &v
			}
		}
		if child, err = s.Store.CreateSession(ctx, in); err != nil {
			return tool.SubagentResult{}, err
		}
		text = subagentIntro + "\n\n" + req.Prompt
	}
	if req.Progress != nil {
		req.Progress(map[string]any{"session_id": child.ID, "agent": ag.Name})
	}

	r := s.runner(child.ID, req.Background)
	pin := PromptInput{
		Text: text, Agent: ag, Model: refString(child.Model),
		ContextLimit: s.ContextLimit, OutputLimit: s.OutputLimit,
	}
	if pin.Model == "" {
		pin.Model = ag.Model
	}
	if s.Models != nil {
		pin.Resolve = TurnResolve(s.Models, s.Store, child.ID, ag.Model)
	}
	scope := ScopeFrom(ctx)
	childModel, capable := s.childModel(child.Model, ag.Model)
	pin.Reasoning = SubagentEffort(scope.Reasoning, scope.Model, childModel, capable)
	if req.Background {
		// The child's turn is not bound to the call: it runs on after the
		// call returns.
		ctx = context.WithoutCancel(ctx)
	}
	if _, err := r.Submit(ctx, pin, session.DeliverySteer); err != nil {
		return tool.SubagentResult{SessionID: child.ID}, err
	}
	if req.Background {
		// The owed result is stored, so a restart can still deliver it.
		if err := s.Store.AddBackgroundChild(ctx, child.ID, parent.ID, ag.Name); err != nil {
			r.Abort()
			return tool.SubagentResult{SessionID: child.ID}, err
		}
		s.watch(parent.ID, child.ID, ag.Name, r)
		return tool.SubagentResult{SessionID: child.ID, Background: true}, nil
	}
	if err := r.Wait(ctx); err != nil {
		// Parent aborted: stop the child and wait for it to settle.
		r.Abort()
		_ = r.Wait(context.Background())
		return tool.SubagentResult{SessionID: child.ID}, err
	}
	msgs, err := s.Store.Messages(context.Background(), child.ID)
	if err != nil {
		return tool.SubagentResult{SessionID: child.ID}, err
	}
	out, outcome := finalText(msgs)
	switch outcome {
	case session.OutcomeAborted:
		return tool.SubagentResult{SessionID: child.ID}, errors.New("subagent was aborted")
	case session.OutcomeFailed:
		return tool.SubagentResult{SessionID: child.ID}, errors.New("subagent turn failed")
	}
	return tool.SubagentResult{SessionID: child.ID, Text: out}, nil
}

// childModel returns the "provider/model" a child's first step runs on (the
// stored model, else what the resolver picks for the agent) and whether that
// model is reasoning capable. Without a resolver it falls back to the stored
// or agent model and counts it as not capable.
func (s *SubagentHost) childModel(stored *session.ModelRef, agentModel string) (string, bool) {
	ref := refString(stored)
	if s.Models == nil {
		if ref == "" {
			ref = agentModel
		}
		return ref, false
	}
	if ref == "" {
		c, err := s.Models.Turn(nil, agentModel)
		if err != nil {
			return "", false
		}
		stored = &session.ModelRef{ProviderID: c.ProviderID, ModelID: c.ModelID}
		ref = refString(stored)
	}
	rr, ok := s.Models.(ReasoningResolver)
	if !ok || stored == nil {
		return ref, false
	}
	return ref, rr.SupportsReasoning(stored.ProviderID, stored.ModelID)
}

// finalText returns the text of the last assistant message that has any, and
// the outcome of the last assistant message.
func finalText(msgs []session.MessageWithParts) (text, outcome string) {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Message.Role != session.RoleAssistant {
			continue
		}
		if outcome == "" {
			outcome = m.Message.Outcome
		}
		var b strings.Builder
		for _, p := range m.Parts {
			if p.Type != session.PartText {
				continue
			}
			var d struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(p.Data, &d) == nil {
				b.WriteString(d.Text)
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			return b.String(), outcome
		}
	}
	return "", outcome
}

// BackgroundChild is a running background child of a session.
type BackgroundChild struct {
	SessionID string `json:"session_id"`
	ParentID  string `json:"parent_session_id"`
	Agent     string `json:"agent"`
}

// watch tracks a background child until its turn ends, then announces the
// end and delivers its result to the parent.
func (s *SubagentHost) watch(parentID, childID, agentName string, r *Runner) {
	s.mu.Lock()
	if s.bg == nil {
		s.bg = map[string]*backgroundChild{}
	}
	bc := &backgroundChild{parentID: parentID, agent: agentName, runner: r}
	s.bg[childID] = bc
	s.mu.Unlock()
	s.publish(event.TypeSubagentStarted, map[string]any{
		"parent_session_id": parentID, "session_id": childID, "agent": agentName,
	})
	go func() {
		_ = r.Wait(context.Background())
		s.mu.Lock()
		delete(s.bg, childID)
		stopped := bc.stopped
		s.mu.Unlock()
		if r.ShuttingDown() {
			// The server is stopping: the result stays owed, and the next
			// start resumes the child and delivers it.
			return
		}
		s.deliver(parentID, childID, agentName, stopped)
	}()
}

// Shutdown stops the running background children for a server stop. Their
// claims and owed results are kept, so the next start resumes them.
func (s *SubagentHost) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	var runners []*Runner
	for _, bc := range s.bg {
		runners = append(runners, bc.runner)
	}
	s.mu.Unlock()
	var first error
	for _, r := range runners {
		if err := r.Shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// deliver announces the end of a background child and, unless it was
// stopped with its parent, sends its result to the parent. Only the caller
// that removes the stored row delivers, so a result goes out at most once.
func (s *SubagentHost) deliver(parentID, childID, agentName string, stopped bool) {
	ctx := context.Background()
	msgs, err := s.Store.Messages(ctx, childID)
	text, outcome := "", session.OutcomeFailed
	if err == nil {
		text, outcome = finalText(msgs)
	}
	s.publish(event.TypeSubagentEnded, map[string]any{
		"parent_session_id": parentID, "session_id": childID, "agent": agentName, "outcome": outcome,
	})
	owed, err := s.Store.TakeBackgroundChild(ctx, childID)
	if err != nil || !owed || stopped || s.Notify == nil {
		return
	}
	_ = s.Notify(ctx, parentID, backgroundNotice(agentName, childID, outcome, text),
		session.Notice{Source: "subagent", State: outcome, SessionID: childID})
}

// IsBackground reports whether a background result of session id is still
// owed; crash recovery leaves those sessions to ResumeBackground.
func (s *SubagentHost) IsBackground(ctx context.Context, id string) bool {
	list, err := s.Store.BackgroundChildren(ctx)
	if err != nil {
		return false
	}
	for _, b := range list {
		if b.SessionID == id {
			return true
		}
	}
	return false
}

// ResumedChild is what ResumeBackground did with one owed result.
type ResumedChild struct {
	SessionID, ParentID string
	// Resumed is set when the child's interrupted turn runs on; its result
	// is delivered when it ends. Otherwise the result was delivered now.
	Resumed bool
	Err     error
}

// ResumeBackground runs at server start, after the other sessions were
// recovered. For each background child whose result is still owed it
// resumes the child's interrupted turn and watches it again, or, when the
// child is not running (it ended just before the stop, or its resume budget
// is spent), delivers the result at once. Children another live process
// runs are left alone.
func (s *SubagentHost) ResumeBackground(ctx context.Context) []ResumedChild {
	list, err := s.Store.BackgroundChildren(ctx)
	if err != nil {
		return []ResumedChild{{Err: err}}
	}
	var out []ResumedChild
	for _, b := range list {
		res := ResumedChild{SessionID: b.SessionID, ParentID: b.ParentID}
		s.mu.Lock()
		_, live := s.bg[b.SessionID]
		s.mu.Unlock()
		if live {
			continue // already watched by this process
		}
		ag, aerr := Resolve(s.config(), b.Agent)
		if aerr != nil {
			ag = Agent{Name: b.Agent}
		}
		r := s.runner(b.SessionID, true)
		in := PromptInput{Agent: ag, ContextLimit: s.ContextLimit, OutputLimit: s.OutputLimit}
		if s.Models != nil {
			in.Resolve = TurnResolve(s.Models, s.Store, b.SessionID, ag.Model)
		}
		rec, err := r.Recover(ctx, in)
		switch {
		case errors.Is(err, session.ErrClaimed):
			continue // another live process runs it and delivers
		case err == nil && !rec.Failed:
			res.Resumed = true
			s.watch(b.ParentID, b.SessionID, b.Agent, r)
		case err == nil, errors.Is(err, session.ErrNotFound):
			// Not running: the turn ended, or was failed for resuming too often.
			s.deliver(b.ParentID, b.SessionID, b.Agent, false)
		default:
			res.Err = err
		}
		out = append(out, res)
	}
	return out
}

func (s *SubagentHost) publish(typ string, v any) {
	if s.Bus != nil {
		_, _ = s.Bus.PublishJSON(typ, v)
	}
}

// backgroundNotice is the message a parent gets when a background child ends.
func backgroundNotice(agentName, childID, outcome, text string) string {
	var b strings.Builder
	switch outcome {
	case session.OutcomeCompleted:
		fmt.Fprintf(&b, "The background subagent @%s (session_id: %s) has finished. Its final response:\n\n", agentName, childID)
		if strings.TrimSpace(text) == "" {
			b.WriteString("(the subagent returned no text)")
		} else {
			b.WriteString(text)
		}
	case session.OutcomeAborted:
		fmt.Fprintf(&b, "The background subagent @%s (session_id: %s) was stopped before it finished.", agentName, childID)
	default:
		fmt.Fprintf(&b, "The background subagent @%s (session_id: %s) failed before it finished.", agentName, childID)
	}
	b.WriteString("\n\nSend it more work with the subagent tool and this session_id.")
	return b.String()
}

// Background lists the running background children of parentID, or of
// every session when parentID is empty.
func (s *SubagentHost) Background(parentID string) []BackgroundChild {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []BackgroundChild{}
	for id, bc := range s.bg {
		if parentID == "" || bc.parentID == parentID {
			out = append(out, BackgroundChild{SessionID: id, ParentID: bc.parentID, Agent: bc.agent})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out
}

// StopChildren stops the running background children of parentID, when the
// parent's turn is stopped or the parent is deleted. Their results are not
// delivered. It returns how many it stopped.
func (s *SubagentHost) StopChildren(parentID string) int {
	s.mu.Lock()
	var stop []*Runner
	var ids []string
	for id, bc := range s.bg {
		if bc.parentID == parentID && !bc.stopped {
			bc.stopped = true
			stop = append(stop, bc.runner)
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		_, _ = s.Store.TakeBackgroundChild(context.Background(), id)
	}
	for _, r := range stop {
		r.Abort()
	}
	return len(stop)
}
