package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func newTurnID() string {
	const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return "trn_" + string(b)
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// turn is one running prompt. Its goroutine is the only writer of its
// assistant messages.
type turn struct {
	r      *Runner
	id     string
	in     PromptInput
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	errMu    sync.Mutex
	storeErr error // first storage failure while streaming
}

func (t *turn) setStoreErr(err error) {
	if err == nil {
		return
	}
	t.errMu.Lock()
	if t.storeErr == nil {
		t.storeErr = err
	}
	t.errMu.Unlock()
}

func (t *turn) getStoreErr() error {
	t.errMu.Lock()
	defer t.errMu.Unlock()
	return t.storeErr
}

// result of one step.
type stepResult struct {
	outcome string // completed, aborted, failed
	err     error  // set for failed
	calls   []provider.ToolCall
	retry   bool // failed with a retryable error and retries remain
}

func (t *turn) run() {
	outcome := session.OutcomeCompleted
	defer func() {
		t.cancel()
		t.r.finish(t, outcome)
	}()
	providerID, model := splitModel(t.in.Model)
	if providerID == "" {
		providerID = t.r.d.Provider.ID()
	}
	maxRetries := resolveMaxRetries(t.r.d.MaxRetries)
	retries := 0 // retries used for the current model request
	for step := 0; ; step++ {
		var res stepResult
		for {
			res = t.step(providerID, model, retries < maxRetries)
			if !res.retry {
				break
			}
			// The failed attempt keeps its parts; the next attempt is a new
			// assistant step.
			if err := t.r.d.Clock.Sleep(t.ctx, RetryDelay(retries)); err != nil {
				res = stepResult{outcome: session.OutcomeAborted}
				break
			}
			retries++
		}
		retries = 0
		if res.outcome != session.OutcomeCompleted {
			outcome = res.outcome
			if res.outcome == session.OutcomeFailed {
				t.publishError(providerID, model, res.err)
			}
			return
		}
		if len(res.calls) == 0 || (t.in.Agent.Steps > 0 && step+1 >= t.in.Agent.Steps) {
			return
		}
		// Tool results are recorded in the tool parts of the step message;
		// the next request carries them.
	}
}

// step runs one model request and its tool calls and completes the
// assistant message of the step with the outcome it returns.
func (t *turn) step(providerID, model string, canRetry bool) stepResult {
	d := t.r.d
	bg := context.Background()
	msgID := session.NewMessageID()
	fail := func(err error) stepResult { return stepResult{outcome: session.OutcomeFailed, err: err} }

	history, err := d.Store.Messages(bg, d.SessionID)
	if err != nil {
		return fail(err)
	}
	if history, err = t.compact(t.ctx, providerID, model, history); err != nil {
		if t.ctx.Err() != nil {
			return stepResult{outcome: session.OutcomeAborted}
		}
		return fail(provider.FromTransport(providerID, model, err))
	}
	var specs []provider.ToolSpec
	if d.Tools != nil {
		specs = d.Tools.Specs()
	}
	var instr []InstructionFile
	if d.Instructions != nil {
		instr = d.Instructions()
	}
	req, err := BuildRequest(RequestInput{
		Agent: t.in.Agent, Model: t.in.Model, Instructions: instr, History: history,
		Tools: specs, MaxOut: t.in.MaxOut, Options: t.in.Option,
	})
	if err != nil {
		return fail(err)
	}
	if err := d.Store.AppendMessage(bg, session.Message{
		ID: msgID, SessionID: d.SessionID, Role: session.RoleAssistant, TurnID: t.id,
		Agent: t.in.Agent.Name, ProviderID: providerID, ModelID: model,
	}); err != nil {
		return fail(err)
	}

	sw := &streamWriter{t: t, msgID: msgID, interval: d.Coalesce}
	var (
		finish   *provider.Finish
		usage    provider.Usage
		calls    []provider.ToolCall
		streamEr error
	)
	for part, err := range d.Provider.Stream(t.ctx, req) {
		if err != nil {
			streamEr = err
			break
		}
		switch p := part.(type) {
		case provider.TextDelta:
			sw.delta(session.PartText, p.Text)
		case provider.ReasoningDelta:
			sw.delta(session.PartReasoning, p.Text)
		case provider.ToolCall:
			calls = append(calls, p)
			sw.toolCall(p)
		case provider.Usage:
			usage = p
		case provider.Finish:
			f := p
			finish = &f
		}
		if finish != nil || t.getStoreErr() != nil {
			break
		}
	}
	sw.close()

	res := stepResult{calls: calls}
	var tin, tout int64
	tin, tout = int64(usage.InputTokens), int64(usage.OutputTokens)
	if finish != nil {
		if finish.InputTokens > 0 || finish.OutputTokens > 0 {
			tin, tout = int64(finish.InputTokens), int64(finish.OutputTokens)
		}
	}
	complete := func(r stepResult, reason string) {
		t.finishMessageTokens(msgID, r, reason, &tin, &tout)
	}
	switch {
	case t.getStoreErr() != nil:
		res.outcome, res.err = session.OutcomeFailed, t.getStoreErr()
	case t.ctx.Err() != nil:
		res.outcome = session.OutcomeAborted
	case streamEr != nil:
		res.outcome, res.err = session.OutcomeFailed, provider.FromTransport(providerID, model, streamEr)
	case finish == nil:
		res.outcome, res.err = session.OutcomeFailed, provider.Dropped(providerID, model)
	case finish.Reason == provider.FinishError:
		res.outcome, res.err = session.OutcomeFailed, provider.NewError(providerID, model, 0, provider.KindServer, "model finished with an error")
	default:
		res.outcome = session.OutcomeCompleted
	}
	if res.outcome != session.OutcomeCompleted {
		sw.abandonTools(res.outcome)
		if res.outcome == session.OutcomeFailed && canRetry && t.getStoreErr() == nil && retryable(res.err) {
			// Another attempt follows: the typed error is stored only when
			// retries are used up.
			complete(stepResult{outcome: res.outcome}, "")
			return stepResult{outcome: res.outcome, err: res.err, retry: true}
		}
		complete(res, "")
		return stepResult{outcome: res.outcome, err: res.err}
	}
	reason := string(finish.Reason)
	t.writeFinish(msgID, reason)
	// Run the tool calls one at a time in the order received. A rejected
	// call ends the turn: the remaining calls do not run.
	for i, c := range calls {
		if t.ctx.Err() != nil {
			sw.abandonTools(session.OutcomeAborted)
			complete(stepResult{outcome: session.OutcomeAborted}, reason)
			return stepResult{outcome: session.OutcomeAborted}
		}
		if t.runTool(sw, c, specs) && t.ctx.Err() == nil {
			for _, rest := range calls[i+1:] {
				if tp := sw.tools[rest.ID]; tp != nil && tp.status == "pending" {
					tp.finish(t, "error", "", "not run: an earlier tool call was rejected by user")
				}
			}
			complete(stepResult{outcome: session.OutcomeCompleted}, reason)
			return stepResult{outcome: session.OutcomeCompleted} // no calls: the turn ends
		}
	}
	if t.ctx.Err() != nil {
		sw.abandonTools(session.OutcomeAborted)
		complete(stepResult{outcome: session.OutcomeAborted}, reason)
		return stepResult{outcome: session.OutcomeAborted}
	}
	complete(stepResult{outcome: session.OutcomeCompleted}, reason)
	return res
}

func (t *turn) finishMessageTokens(msgID string, res stepResult, reason string, tin, tout *int64) {
	c := session.Completion{Outcome: res.outcome, FinishReason: reason, TokensInput: tin, TokensOutput: tout}
	if res.err != nil {
		var pe *provider.Error
		if errors.As(res.err, &pe) {
			c.Error = mustJSON(pe)
		} else {
			c.Error = mustJSON(map[string]string{"message": res.err.Error()})
		}
	}
	t.setStoreErr(t.r.d.Store.CompleteMessage(context.Background(), msgID, c))
}

func (t *turn) publishError(providerID, model string, err error) {
	if t.r.d.Bus == nil || err == nil {
		return
	}
	var pe *provider.Error
	payload := map[string]any{"session_id": t.r.d.SessionID, "provider_id": providerID, "model_id": model}
	if errors.As(err, &pe) {
		payload["error"] = pe
	} else {
		payload["error"] = map[string]string{"message": err.Error()}
	}
	_, _ = t.r.d.Bus.PublishJSON(event.TypeSessionError, payload)
}

func (t *turn) writeFinish(msgID, reason string) {
	err := t.r.d.Store.UpsertPart(context.Background(), session.Part{
		ID: session.NewPartID(), MessageID: msgID, Type: session.PartFinish,
		Data: mustJSON(map[string]string{"reason": reason}),
	})
	t.setStoreErr(err)
}

// runTool runs one call and records its result in the call's tool part. A
// disabled, unknown or failing tool gives an error result.
//
// It reports true when the user rejected the call (or the turn was aborted
// while the permission request was pending); the caller then ends the turn.
func (t *turn) runTool(sw *streamWriter, c provider.ToolCall, specs []provider.ToolSpec) (rejected bool) {
	tp := sw.tools[c.ID]
	if tp == nil {
		return false
	}
	known := false
	for _, s := range specs {
		if s.Name == c.Name {
			known = true
			break
		}
	}
	switch {
	case !known:
		tp.finish(t, "error", "", "unknown tool: "+c.Name)
		return false
	case !t.in.Agent.ToolEnabled(c.Name):
		tp.finish(t, "error", "", "tool "+c.Name+" is not enabled for agent "+t.in.Agent.Name)
		return false
	}
	tp.start(t)
	ctx := WithCallScope(t.ctx, t.r.callScope(t.in.Agent.Permissions))
	out, err := t.r.d.Tools.Run(ctx, c)
	switch {
	case errors.Is(err, ErrRejected):
		// Also covers an abort while the permission request was pending.
		tp.finish(t, "error", "", ErrRejected.Error())
		return true
	case t.ctx.Err() != nil:
		tp.finish(t, "error", "", "aborted")
	case err != nil:
		tp.finish(t, "error", "", err.Error())
	default:
		tp.finish(t, "completed", out, "")
	}
	return false
}

// streamWriter appends streamed parts to one assistant message in arrival
// order and commits each part at most once per interval; close commits the
// final state of every part.
type streamWriter struct {
	t        *turn
	msgID    string
	interval time.Duration
	cur      *liveText // open text or reasoning part
	texts    []*liveText
	tools    map[string]*liveTool
	order    []*liveTool
}

func (w *streamWriter) delta(typ, text string) {
	if text == "" {
		return
	}
	if w.cur == nil || w.cur.typ != typ {
		w.cur = &liveText{t: w.t, id: session.NewPartID(), msgID: w.msgID, typ: typ, interval: w.interval}
		w.texts = append(w.texts, w.cur)
	}
	w.cur.append(text)
}

func (w *streamWriter) toolCall(c provider.ToolCall) {
	w.cur = nil
	if w.tools == nil {
		w.tools = map[string]*liveTool{}
	}
	tp := &liveTool{id: session.NewPartID(), msgID: w.msgID, call: c, status: "pending"}
	w.tools[c.ID] = tp
	w.order = append(w.order, tp)
	tp.commit(w.t)
}

func (w *streamWriter) close() {
	for _, p := range w.texts {
		p.close()
	}
}

// abandonTools marks tool parts that never finished.
func (w *streamWriter) abandonTools(outcome string) {
	for _, tp := range w.order {
		if tp.status == "pending" || tp.status == "running" {
			msg := "aborted"
			if outcome == session.OutcomeFailed {
				msg = "the turn failed before the tool ran"
			}
			tp.finish(w.t, "error", "", msg)
		}
	}
}

// liveText is a streamed text or reasoning part.
type liveText struct {
	t        *turn
	id       string
	msgID    string
	typ      string
	interval time.Duration

	mu      sync.Mutex
	text    strings.Builder
	last    time.Time
	dirty   bool
	created bool
	timer   *time.Timer
}

func (p *liveText) append(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text.WriteString(s)
	p.dirty = true
	wait := p.interval - time.Since(p.last)
	switch {
	case !p.created || wait <= 0:
		p.commitLocked()
	case p.timer == nil:
		p.timer = time.AfterFunc(wait, p.flush)
	}
}

func (p *liveText) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.timer = nil
	if p.dirty {
		p.commitLocked()
	}
}

func (p *liveText) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.dirty {
		p.commitLocked()
	}
}

func (p *liveText) commitLocked() {
	err := p.t.r.d.Store.UpsertPart(context.Background(), session.Part{
		ID: p.id, MessageID: p.msgID, Type: p.typ,
		Data: mustJSON(map[string]string{"text": p.text.String()}),
	})
	p.t.setStoreErr(err)
	p.created, p.dirty, p.last = true, false, time.Now()
}

// liveTool is the part of one tool call; it links call and result by call id.
type liveTool struct {
	id, msgID string
	call      provider.ToolCall
	status    string
	output    string
	errText   string
	start_    int64
	end_      int64
}

func (tp *liveTool) commit(t *turn) {
	data := map[string]any{"tool": tp.call.Name, "input": json.RawMessage(tp.input()), "status": tp.status}
	if tp.output != "" {
		data["output"] = tp.output
	}
	if tp.errText != "" {
		data["error"] = tp.errText
	}
	if tp.start_ != 0 {
		data["time_start"] = tp.start_
	}
	if tp.end_ != 0 {
		data["time_end"] = tp.end_
	}
	err := t.r.d.Store.UpsertPart(context.Background(), session.Part{
		ID: tp.id, MessageID: tp.msgID, Type: session.PartTool, CallID: tp.call.ID, Data: mustJSON(data),
	})
	t.setStoreErr(err)
}

func (tp *liveTool) input() []byte {
	if json.Valid(tp.call.Arguments) {
		return tp.call.Arguments
	}
	if len(tp.call.Arguments) == 0 {
		return []byte("{}")
	}
	return mustJSON(string(tp.call.Arguments)) // keep invalid arguments as a string
}

func (tp *liveTool) start(t *turn) {
	tp.status, tp.start_ = "running", time.Now().UnixMilli()
	tp.commit(t)
}

func (tp *liveTool) finish(t *turn, status, output, errText string) {
	tp.status, tp.output, tp.errText, tp.end_ = status, output, errText, time.Now().UnixMilli()
	tp.commit(t)
}
