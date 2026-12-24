package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// ErrBusy means an operation that needs an idle session (such as revert)
// was asked while a turn runs. The API maps it to 409 conflict. Prompts
// never get it: they wait in the Inbox.
var ErrBusy = errors.New("agent: a turn is already running for this session")

// DefaultCoalesce is the minimum time between two commits of one streaming part.
const DefaultCoalesce = 50 * time.Millisecond

// ToolOutput is what a tool run returns to the loop.
type ToolOutput struct {
	Text string
	// Metadata is stored on the tool part, e.g. a child session id.
	Metadata map[string]any
	// Spill describes the file holding the full output when Text (or the
	// error text) was cut: path, lines and bytes. It is stored on the tool
	// part as "spill".
	Spill map[string]any
}

// ToolExecutor lists and runs the tools of a turn. A returned error becomes
// an error tool result; the turn continues.
type ToolExecutor interface {
	// Specs lists every tool on offer (before the agent filter).
	Specs() []provider.ToolSpec
	// Run runs one call. It must return promptly after ctx is cancelled.
	// It validates the arguments against the tool's input schema. progress,
	// when not nil, receives metadata while the call runs.
	Run(ctx context.Context, call provider.ToolCall, progress func(map[string]any)) (ToolOutput, error)
}

// Deps are the collaborators of a Runner.
type Deps struct {
	Store     *session.Store
	Bus       *event.Bus
	SessionID string
	// ResolveRefs re-resolves the Refs of a stored Inbox item into attachment
	// parts when its in-memory input is gone; may be nil.
	ResolveRefs func(ctx context.Context, sessionID string, refs json.RawMessage) ([]session.Part, error)
	Provider    provider.Provider
	Tools       ToolExecutor // may be nil: no tools
	// Instructions returns the project instruction files for each request.
	Instructions func() []InstructionFile
	// Environment describes where the session runs, for the environment
	// instruction entry; nil leaves the entry out.
	Environment func() Environment
	// Coalesce is the commit interval for streamed parts; 0 uses DefaultCoalesce.
	Coalesce time.Duration
	// MaxRetries is runtime.max_retries (0..10); nil uses the default of 10.
	MaxRetries *int
	// Clock waits out retry delays; nil uses real time. A Clock that also
	// implements NowClock gives the time of the retry schedule.
	Clock Clock
	// Random returns values in [0, 1) for the retry jitter; nil uses
	// math/rand/v2.
	Random func() float64
	// Compaction holds the compaction.* settings; nil uses
	// DefaultCompaction.
	Compaction *CompactionSettings
	// Snapshots records the work tree at the start and end of each step;
	// nil records nothing.
	Snapshots *snapshot.Store
	// SnapshotsFor returns the snapshot store of a session folder other
	// than the project folder (a git worktree). Nil uses Snapshots.
	SnapshotsFor func(dir string) *snapshot.Store
	// Instance is the random id of this process (see NewInstanceID). When
	// set, every turn holds a claim on its session (see claim.go); empty
	// turns claims off, e.g. for subagent child sessions, whose parent's
	// claim covers them.
	Instance string
	// Beat waits between claim heartbeats; nil uses real time.
	Beat Clock
	// Now tells the time for the cache life check of background
	// precompute and for the date instruction entry; nil uses time.Now.
	Now func() time.Time
	// Titles names a top-level session after its first prompt, in the
	// background; nil generates no titles (e.g. subagent child sessions).
	Titles *Titler
	// Hooks fires the prompt, retry and session.idle hooks of the session;
	// nil fires nothing. Tool hooks belong to the Toolbox.
	Hooks *hook.Runner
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
	// the Model_Catalog; a ContextLimit of 0 means unknown and turns
	// automatic compaction off.
	ContextLimit int
	OutputLimit  int
	// Images reports that the model accepts image input; Resolve replaces
	// it at every step.
	Images bool
	// Prices are the catalog prices of the model, used for the cost of each
	// response; nil records no cost.
	Prices *session.Prices
	// Resolve, when set, picks the model at the start of every step and
	// replaces Model and the limits. An error fails the turn; it should be a
	// *provider.Error of kind no_model or model_unavailable.
	Resolve func() (ResolvedModel, error)
	// Synthetic marks a prompt the runtime writes itself (a background
	// subagent's result); it is stored as a synthetic user message.
	Synthetic bool
	// Attachments are the attachment parts stored on the user message after
	// its text part, in order. Refs is the JSON of the prompt's skills,
	// agents and files, stored on the Inbox item; applying the Refs of an
	// item whose in-memory input is gone (a restart) is the seam of the
	// queued-delivery work.
	Attachments []session.Part
	Refs        json.RawMessage
	// Reasoning is the effort recorded for this prompt. "" means "use the
	// effort recorded on the originating user message" (resume, recover,
	// compact) or, when none is recorded, medium for a capable model.
	Reasoning provider.Effort
	// Notice describes a synthetic prompt the runtime writes (a background
	// subagent's result); it is stored on the Inbox item and the user
	// message.
	Notice *session.Notice

	// reasoningCapable is ResolvedModel.Reasoning of the current step's
	// model; Resolve sets it at every step.
	reasoningCapable bool
	// modelInfo is ResolvedModel.Info of the current step's model.
	modelInfo *provider.ModelInfo
}

// ResolvedModel is the model of one step.
type ResolvedModel struct {
	// Model is "provider/model".
	Model        string
	ContextLimit int
	OutputLimit  int
	// Images reports that the model accepts image input.
	Images bool
	// Prices are the catalog prices of the model; nil when unknown.
	Prices *session.Prices
	// Reasoning reports that the model is reasoning capable
	// (Capabilities.Reasoning of the step's model).
	Reasoning bool
	// Info describes the model for the adapters; nil when the resolver
	// cannot tell (a model the catalog does not list).
	Info *provider.ModelInfo
}

// TurnInfo identifies an accepted prompt.
type TurnInfo struct {
	MessageID string
	TurnID    string
}

// Runner runs the turns of one session, one at a time.
type Runner struct {
	d         Deps
	mu        sync.Mutex
	t         *turn
	projectID string
	// inputs holds the settings of prompts submitted in this process by
	// inbox id until they are delivered; last is the latest prompt, used
	// for items without an entry.
	inputs  map[string]PromptInput
	last    PromptInput
	hasLast bool
	// claim state (claim.go): beatStop ends the heartbeat of the running
	// turn; closing is set by Shutdown, which keeps the claim.
	beatStop context.CancelFunc
	closing  bool
	// background precompute (precompute.go), guarded by pmu: pre is the
	// held summary; preOff is set by StopPrecompute.
	pmu    sync.Mutex
	pre    *precompute
	preOff bool
}

// NewRunner returns a Runner for d.SessionID.
func NewRunner(d Deps) *Runner {
	if d.Coalesce <= 0 {
		d.Coalesce = DefaultCoalesce
	}
	if d.Clock == nil {
		d.Clock = realClock{}
	}
	if d.Beat == nil {
		d.Beat = realClock{}
	}
	if d.Tools != nil {
		d.Tools = graceTools{inner: d.Tools, grace: AbortGrace}
	}
	return &Runner{d: d}
}

// Abort cancels the running turn. It reports whether a turn was running.
func (r *Runner) Abort() bool { return r.Interrupt() }

// Busy reports whether a turn is running.
func (r *Runner) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t != nil
}

// Wait blocks until no turn runs (turns started from the Inbox included)
// and session.idle was published, or ctx is done.
func (r *Runner) Wait(ctx context.Context) error {
	for {
		r.mu.Lock()
		t := r.t
		r.mu.Unlock()
		if t == nil {
			return nil
		}
		select {
		case <-t.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// callScope is the scope the Toolbox needs for a call: session, project and
// the selected agent's permission rules. The project id is read once.
func (r *Runner) callScope(agentPerms config.Permissions) CallScope {
	dir := r.directory()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.projectID == "" && r.d.Store != nil {
		if s, err := r.d.Store.GetSession(context.Background(), r.d.SessionID); err == nil {
			r.projectID = s.ProjectID
		}
	}
	return CallScope{SessionID: r.d.SessionID, ProjectID: r.projectID, Permissions: agentPerms, Directory: dir}
}

// finish clears the active turn and releases its claim (Shutdown keeps
// it). After a completed turn it starts the next
// one from the pending Inbox items (steer first, then queue); an aborted or
// failed turn parks them until new input or a resume. When no turn starts it
// publishes session.idle. Clearing and starting happen under r.mu, so a
// prompt arriving meanwhile is either picked up here or starts its own turn.
func (r *Runner) finish(t *turn, outcome string) {
	r.mu.Lock()
	r.t = nil
	r.endClaimLocked()
	var next *turn
	if outcome == session.OutcomeCompleted && !r.closing {
		// A storage error leaves the items pending; the session goes idle.
		next, _, _ = r.startNextLocked()
	}
	if next == nil && !r.closing && r.idleHookLocked(t, outcome) && outcome == session.OutcomeCompleted {
		next, _, _ = r.startNextLocked()
	}
	if next == nil && !r.closing && outcome == session.OutcomeCompleted {
		r.precomputeAtIdle(t)
	}
	if next == nil && r.d.Bus != nil {
		_, _ = r.d.Bus.PublishJSON(event.TypeSessionIdle, map[string]any{
			"session_id": r.d.SessionID, "turn_id": t.id, "outcome": outcome,
		})
	}
	r.mu.Unlock()
	close(t.done)
}

// idleHookLocked fires session.idle before the session goes idle and stores
// the prompts its handlers added as pending Inbox items, with the settings of
// the latest prompt. It reports whether it stored any. Handlers run under
// r.mu, so they must not call the Runner. The caller holds r.mu.
func (r *Runner) idleHookLocked(t *turn, outcome string) bool {
	if !r.d.Hooks.Has(hook.SessionIdle) || r.d.Store == nil {
		return false
	}
	edit := &hook.IdleEdit{Outcome: outcome}
	_ = r.d.Hooks.Fire(context.Background(), &hook.Event{
		Point: hook.SessionIdle, SessionID: r.d.SessionID, Agent: t.in.Agent.Name, Idle: edit,
	})
	added := false
	for _, p := range edit.Add {
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		delivery := p.Delivery
		if delivery != session.DeliveryQueue {
			delivery = session.DeliverySteer
		}
		_, err := r.d.Store.AddInbox(context.Background(), session.InboxItem{
			SessionID: r.d.SessionID, Kind: session.InboxPrompt, Delivery: delivery,
			Text: p.Text, Agent: t.in.Agent.Name,
		})
		if err != nil {
			r.d.Hooks.Logf("hook %s: store prompt: %v", hook.SessionIdle, err)
			continue
		}
		added = true
	}
	return added
}

func splitModel(m string) (providerID, model string) {
	if i := strings.IndexByte(m, '/'); i >= 0 {
		return m[:i], m[i+1:]
	}
	return "", m
}

// directory returns the working folder the session is switched to, or ""
// for the project folder. It is read on every call, so a switch applies to
// the next tool call.
func (r *Runner) directory() string {
	if r.d.Store == nil {
		return ""
	}
	s, err := r.d.Store.GetSession(context.Background(), r.d.SessionID)
	if err != nil {
		return ""
	}
	return s.Directory
}

// snapshots returns the snapshot store of the session's current folder.
func (r *Runner) snapshots() *snapshot.Store {
	if r.d.SnapshotsFor != nil {
		if dir := r.directory(); dir != "" {
			if s := r.d.SnapshotsFor(dir); s != nil {
				return s
			}
		}
	}
	return r.d.Snapshots
}
