package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// ErrBusy is returned when a prompt arrives while a turn is running. The API
// maps it to 409 conflict. Nothing is changed in that case.
var ErrBusy = errors.New("agent: a turn is already running for this session")

// DefaultCoalesce is the minimum time between two commits of one streaming part.
const DefaultCoalesce = 50 * time.Millisecond

// ToolExecutor lists and runs the tools of a turn. A returned error becomes
// an error tool result; the turn continues.
type ToolExecutor interface {
	// Specs lists every tool on offer (before the agent filter).
	Specs() []provider.ToolSpec
	// Run runs one call. It must return promptly after ctx is cancelled.
	// It validates the arguments against the tool's input schema.
	Run(ctx context.Context, call provider.ToolCall) (string, error)
}

// Deps are the collaborators of a Runner.
type Deps struct {
	Store     *session.Store
	Bus       *event.Bus
	SessionID string
	Provider  provider.Provider
	Tools     ToolExecutor // may be nil: no tools
	// Instructions returns the project instruction files for each request.
	Instructions func() []InstructionFile
	// Coalesce is the commit interval for streamed parts; 0 uses DefaultCoalesce.
	Coalesce time.Duration
	// MaxRetries is runtime.max_retries (0..10); nil uses the default of 3.
	MaxRetries *int
	// Clock waits out retry delays; nil uses real time.
	Clock Clock
	// Compaction holds compaction.auto and compaction.reserve_tokens; nil
	// uses DefaultCompaction.
	Compaction *CompactionSettings
}

// PromptInput is one prompt sent to a session.
type PromptInput struct {
	Text  string
	Agent Agent
	// Model is "provider/model"; it is sent as Request.Model.
	Model  string
	MaxOut int
	Option map[string]any
	// ContextLimit and OutputLimit are the token limits of the model from
	// the Model_Catalog; 0 means unknown and turns compaction off.
	ContextLimit int
	OutputLimit  int
}

// TurnInfo identifies an accepted prompt.
type TurnInfo struct {
	MessageID string
	TurnID    string
}

// Runner runs the turns of one session, one at a time.
type Runner struct {
	d  Deps
	mu        sync.Mutex
	t         *turn
	projectID string
}

// NewRunner returns a Runner for d.SessionID.
func NewRunner(d Deps) *Runner {
	if d.Coalesce <= 0 {
		d.Coalesce = DefaultCoalesce
	}
	if d.Clock == nil {
		d.Clock = realClock{}
	}
	if d.Tools != nil {
		d.Tools = graceTools{inner: d.Tools, grace: AbortGrace}
	}
	return &Runner{d: d}
}

// Start commits the user message and runs the turn in the background. It
// returns ErrBusy while another turn runs. The turn is not bound to ctx; use
// Abort to stop it.
func (r *Runner) Start(ctx context.Context, in PromptInput) (TurnInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t != nil {
		return TurnInfo{}, ErrBusy
	}
	info := TurnInfo{MessageID: session.NewMessageID(), TurnID: newTurnID()}
	user := session.Message{
		ID: info.MessageID, SessionID: r.d.SessionID, Role: session.RoleUser,
		TurnID: info.TurnID, Agent: in.Agent.Name,
	}
	if err := r.d.Store.AppendMessage(ctx, user); err != nil {
		return TurnInfo{}, err
	}
	if err := r.d.Store.UpsertPart(ctx, session.Part{
		ID: session.NewPartID(), MessageID: user.ID, Type: session.PartText,
		Data: mustJSON(map[string]any{"text": in.Text}),
	}); err != nil {
		return TurnInfo{}, err
	}
	tctx, cancel := context.WithCancel(context.Background())
	t := &turn{r: r, id: info.TurnID, in: in, ctx: tctx, cancel: cancel, done: make(chan struct{})}
	r.t = t
	go t.run()
	return info, nil
}

// Abort cancels the running turn. It reports whether a turn was running.
func (r *Runner) Abort() bool { return r.Interrupt() }

// Busy reports whether a turn is running.
func (r *Runner) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t != nil
}

// Wait blocks until the running turn (if any) has ended and published
// session.idle, or ctx is done.
func (r *Runner) Wait(ctx context.Context) error {
	r.mu.Lock()
	t := r.t
	r.mu.Unlock()
	if t == nil {
		return nil
	}
	select {
	case <-t.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// callScope is the scope the Toolbox needs for a call: session, project and
// the selected agent's permission rules. The project id is read once.
func (r *Runner) callScope(agentPerms config.Permissions) CallScope {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.projectID == "" && r.d.Store != nil {
		if s, err := r.d.Store.GetSession(context.Background(), r.d.SessionID); err == nil {
			r.projectID = s.ProjectID
		}
	}
	return CallScope{SessionID: r.d.SessionID, ProjectID: r.projectID, Permissions: agentPerms}
}

// finish clears the active turn, then publishes session.idle exactly once.
func (r *Runner) finish(t *turn, outcome string) {
	r.mu.Lock()
	r.t = nil
	r.mu.Unlock()
	if r.d.Bus != nil {
		_, _ = r.d.Bus.PublishJSON(event.TypeSessionIdle, map[string]any{
			"session_id": r.d.SessionID, "turn_id": t.id, "outcome": outcome,
		})
	}
	close(t.done)
}

func splitModel(m string) (providerID, model string) {
	if i := strings.IndexByte(m, '/'); i >= 0 {
		return m[:i], m[i+1:]
	}
	return "", m
}
