package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// textTooManyResumes is the error of a turn that used up its resumes. The
// restart text is in continuation.go.
const textTooManyResumes = "The turn was interrupted too often and is not resumed."

// ErrNoInstance means Recover was called on a Runner without Deps.Instance.
var ErrNoInstance = errors.New("agent: crash recovery needs an instance id")

// NewInstanceID returns a random id for the claims of this process.
func NewInstanceID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "ins_" + hex.EncodeToString(b)
}

// checkClaimLocked fails with session.ErrClaimed when another live process
// holds a fresh claim on the session. The caller holds r.mu.
func (r *Runner) checkClaimLocked(ctx context.Context) error {
	elsewhere, err := r.d.Store.ClaimedElsewhere(ctx, r.d.SessionID, r.d.Instance)
	if err != nil {
		return err
	}
	if elsewhere {
		return session.ErrClaimed
	}
	return nil
}

// beginTx is the transaction that starts a turn: it takes the claim (when
// claims are on), settles stale state and delivers it, when set, as the
// turn's first user message.
func (r *Runner) beginTx(ctx context.Context, it *session.InboxItem, msgID, turnID, agentName string, extra []session.Part) error {
	var ts session.TurnStart
	if r.d.Instance != "" {
		ts.Claim = session.Claim{Instance: r.d.Instance}
	}
	if it != nil {
		ts.ItemID = it.ID
		ts.User, ts.Text = r.userMessage(*it, msgID, turnID, agentName)
		ts.Extra = extra
	}
	_, err := r.d.Store.BeginTurn(ctx, r.d.SessionID, ts)
	return err
}

// startBeatLocked renews the claim every session.ClaimBeat while the turn
// runs. The caller holds r.mu.
func (r *Runner) startBeatLocked() {
	if r.d.Instance == "" {
		return
	}
	if r.beatStop != nil {
		r.beatStop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.beatStop = cancel
	store, id, inst, clock := r.d.Store, r.d.SessionID, r.d.Instance, r.d.Beat
	go func() {
		for clock.Sleep(ctx, session.ClaimBeat) == nil {
			_ = store.BeatClaim(context.Background(), id, inst)
		}
	}()
}

// endClaimLocked stops the heartbeat and releases the claim after a
// terminal outcome; after Shutdown the claim is kept for the next start.
// The caller holds r.mu.
func (r *Runner) endClaimLocked() {
	if r.beatStop != nil {
		r.beatStop()
		r.beatStop = nil
	}
	if r.d.Instance == "" || r.closing {
		return
	}
	_ = r.d.Store.ReleaseClaim(context.Background(), r.d.SessionID, r.d.Instance)
}

// Shutdown is the graceful stop of the process: it stops the heartbeat,
// aborts the running turn and waits for it (or ctx), but keeps the claim,
// so the next start resumes the turn. Afterwards a completed turn chains no
// next one and no turn releases its claim; call it once the server takes no
// more requests.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.StopPrecompute()
	r.mu.Lock()
	r.closing = true
	if r.beatStop != nil {
		r.beatStop()
		r.beatStop = nil
	}
	t := r.t
	r.mu.Unlock()
	if t == nil {
		return nil
	}
	t.cancel()
	select {
	case <-t.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ShuttingDown reports whether Shutdown was called.
func (r *Runner) ShuttingDown() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closing
}

// Recovered tells what Recover did.
type Recovered struct {
	TurnID string
	// MessageID is the synthetic restart message; empty when Failed.
	MessageID string
	// Failed is set when the resume budget was spent: the turn was failed
	// and the claim released instead.
	Failed bool
}

// Recover resumes the orphaned turn of the session at server start. It
// takes over the claim (which settles the state the stopped process left
// open), stores the synthetic restart message and runs the turn on, under
// the turn id of the latest message. After session.MaxResumes resumes it
// fails the turn with an "interrupted too often" message and leaves the
// claim released. in gives the settings of the turn and of later Inbox
// items stored before the restart. A fresh claim fails with
// session.ErrClaimed, a missing one with session.ErrNotFound.
func (r *Runner) Recover(ctx context.Context, in PromptInput) (Recovered, error) {
	if r.d.Instance == "" {
		return Recovered{}, ErrNoInstance
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t != nil {
		return Recovered{}, ErrBusy
	}
	_, err := r.d.Store.TakeOver(ctx, r.d.SessionID, r.d.Instance)
	if err != nil && !errors.Is(err, session.ErrResumeBudget) {
		return Recovered{}, err
	}
	msgs, merr := r.d.Store.Messages(ctx, r.d.SessionID)
	if merr != nil {
		r.endClaimLocked()
		return Recovered{}, merr
	}
	turnID, providerID, model := lastTurn(msgs)
	if turnID == "" {
		turnID = newTurnID()
	}
	if errors.Is(err, session.ErrResumeBudget) {
		return Recovered{TurnID: turnID, Failed: true}, r.failResumesLocked(ctx, turnID, providerID, model, in.Agent.Name)
	}
	r.last, r.hasLast = in, true
	in.Text = textRestart
	msgID := session.NewMessageID()
	err = r.d.Store.AppendMessage(ctx, session.Message{
		ID: msgID, SessionID: r.d.SessionID, Role: session.RoleUser, TurnID: turnID,
		Agent: in.Agent.Name, Synthetic: true,
	})
	if err == nil {
		err = r.d.Store.UpsertPart(ctx, session.Part{
			ID: session.NewPartID(), MessageID: msgID, Type: session.PartText,
			Data: mustJSON(map[string]any{"text": textRestart}),
		})
	}
	if err != nil {
		r.endClaimLocked()
		return Recovered{}, err
	}
	t := &turn{r: r, id: turnID, in: in, userMsg: msgID, done: make(chan struct{})}
	r.launchLocked(t, "")
	return Recovered{TurnID: turnID, MessageID: msgID}, nil
}

// lastTurn returns the turn id of the latest message and the provider and
// model of the latest assistant message.
func lastTurn(msgs []session.MessageWithParts) (turnID, providerID, model string) {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i].Message
		if turnID == "" {
			turnID = m.TurnID
		}
		if m.Role == session.RoleAssistant && providerID == "" && model == "" {
			providerID, model = m.ProviderID, m.ModelID
		}
		if turnID != "" && (providerID != "" || model != "") {
			break
		}
	}
	return turnID, providerID, model
}

// failResumesLocked ends a turn whose resume budget is spent: it stores a
// failed assistant message saying so and publishes session.error and
// session.idle. The claim is already released.
func (r *Runner) failResumesLocked(ctx context.Context, turnID, providerID, model, agentName string) error {
	errJSON := session.InterruptedError(providerID, model, textTooManyResumes)
	done := time.Now().UnixMilli()
	if err := r.d.Store.AppendMessage(ctx, session.Message{
		ID: session.NewMessageID(), SessionID: r.d.SessionID, Role: session.RoleAssistant, TurnID: turnID,
		Agent: agentName, ProviderID: providerID, ModelID: model,
		Outcome: session.OutcomeFailed, Error: errJSON, TimeCompleted: &done,
	}); err != nil {
		return err
	}
	if r.d.Bus != nil {
		_, _ = r.d.Bus.PublishJSON(event.TypeSessionError, map[string]any{
			"session_id": r.d.SessionID, "provider_id": providerID, "model_id": model, "error": errJSON,
		})
		_, _ = r.d.Bus.PublishJSON(event.TypeSessionIdle, map[string]any{
			"session_id": r.d.SessionID, "turn_id": turnID, "outcome": session.OutcomeFailed,
		})
	}
	return nil
}
