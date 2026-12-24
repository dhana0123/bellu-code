package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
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
	r       *Runner
	id      string
	userMsg string // the user message that started the turn
	in      PromptInput
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}

	errMu    sync.Mutex
	storeErr error // first storage failure while streaming

	// manual lists delivered compact items whose compaction has not run.
	manual []string
	// compactTurn is set while the turn was started by a compact item and
	// no prompt joined it: it ends after the compaction.
	compactTurn bool
	manualErr   error // the latest failed manual compaction

	// steps counts the model requests of the turn (retries included); it
	// numbers the step.* events. Only the turn goroutine touches it.
	steps int

	// reasoningOff is set once a request was redone without reasoning: the
	// rest of the turn is sent without it (Req 4.4).
	reasoningOff bool
	// mediaRecoveries counts the media recoveries of the turn (at most
	// MaxMediaRecoveries); once one ran, every request of the turn keeps
	// only the newest mediaKeep images. Stored messages are never changed.
	mediaRecoveries int
	mediaKeep       int
	// effort is the effort sent on the current step; its tool calls carry
	// it in their CallScope. Set before the step's tools start.
	effort provider.Effort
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
	finish  provider.FinishReason // set for completed
	// empty: the step finished with stop and showed no text (beyond
	// whitespace) and no tool call. Reasoning does not count.
	empty bool
	// retry: failed with a retryable error that the step's retry policy
	// retries after delay. msgID is the failed attempt; output is set when
	// it produced text, reasoning or a tool call before failing.
	retry  bool
	delay  time.Duration
	msgID  string
	output bool
	// overflow: the request was rejected as too long before any output and
	// an overflow compaction may follow. The step message is left open:
	// settle completes it. estimate is the size of the rejected request.
	overflow bool
	estimate int
	settle   func(stepResult)
	// rejected: the provider rejected the request's reasoning options
	// before any output (Req 4.1). The attempt msgID is completed without
	// an error; the step is redone once without reasoning.
	rejected bool
	// media: the provider rejected the request's media before any output.
	// The attempt msgID is completed without an error; the step is redone
	// on a request with fewer images, without using the retry budget.
	media bool
}

func (t *turn) run() {
	outcome := session.OutcomeCompleted
	defer func() {
		t.cancel()
		t.r.finish(t, outcome)
	}()
	providerID, model := splitModel(t.in.Model)
	if providerID == "" && t.r.d.Provider != nil {
		providerID = t.r.d.Provider.ID()
	}
	maxRetries := resolveMaxRetries(t.r.d.MaxRetries)
	if t.in.Reasoning == provider.EffortNone {
		// Resume, recover, continue: the effort recorded on the originating
		// user message (Req 2.7).
		if history, err := t.r.d.Store.Messages(context.Background(), t.r.d.SessionID); err == nil {
			t.in.Reasoning = recordedEffort(history)
		}
	}
	lengthRow := 0 // consecutive steps that finished with reason length
	emptyRow := 0  // consecutive steps that were empty responses
	// n counts the steps of the turn from 1; delivered input starts it again.
	for n := 1; ; n++ {
		// The model is resolved first, so a manual compaction at the
		// boundary uses the model of the step.
		if t.in.Resolve != nil {
			rm, err := t.in.Resolve()
			if err != nil {
				outcome = session.OutcomeFailed
				t.publishError(providerID, model, err)
				return
			}
			t.in.Model, t.in.ContextLimit, t.in.OutputLimit = rm.Model, rm.ContextLimit, rm.OutputLimit
			t.in.Prices = rm.Prices
			t.in.Images = rm.Images
			t.in.reasoningCapable = rm.Reasoning
			t.in.modelInfo = rm.Info
			providerID, model = splitModel(rm.Model)
		}
		// Inbox boundary: pending steer items join the turn here.
		if k, err := t.boundary(providerID, model); err != nil {
			outcome = t.boundaryOutcome(providerID, model, err)
			return
		} else if k > 0 {
			n = 1
			lengthRow = 0
			emptyRow = 0
		}
		if t.compactTurn {
			// A turn of its own for a compact item ends after it.
			if t.manualErr != nil {
				outcome = session.OutcomeFailed
			}
			return
		}
		// The step that reaches the agent's step limit is the last one: it
		// is sent with tools off and the wrap-up text. Built-in agents have
		// no limit (Steps 0).
		wrapUp := t.in.Agent.Steps > 0 && n >= t.in.Agent.Steps
		var res stepResult
		overflowUsed := false // one overflow compaction per step
		// Each step has its own retry budget.
		policy := NewRetryPolicy(maxRetries, t.r.d.Clock, t.r.d.Random)
		for {
			res = t.step(providerID, model, policy, t.compaction().Auto && !overflowUsed, wrapUp)
			if res.overflow {
				overflowUsed = true
				err := t.recoverOverflow(providerID, model, res.estimate)
				switch {
				case t.ctx.Err() != nil:
					res.settle(stepResult{outcome: session.OutcomeAborted})
					res = stepResult{outcome: session.OutcomeAborted}
				case err != nil:
					// The turn fails with the overflow, not the compaction
					// error; compaction.failed carries that one.
					res.settle(stepResult{outcome: session.OutcomeFailed, err: res.err})
					res = stepResult{outcome: session.OutcomeFailed, err: res.err}
				default:
					res.settle(stepResult{outcome: session.OutcomeFailed})
					continue // redo the step on the compacted history
				}
				break
			}
			if res.media {
				continue // redo on the trimmed request; no retry budget used
			}
			if res.rejected {
				// Redo once without reasoning; the retry budget is not used.
				t.reasoningOff = true
				if err := t.addReasoningNotice(res.msgID, res.err); err != nil {
					res = stepResult{outcome: session.OutcomeFailed, err: err}
					break
				}
				continue
			}
			if !res.retry {
				break
			}
			// The failed attempt keeps its parts; the next attempt is a new
			// assistant step. After partial output a synthetic message asks
			// the model to continue from there.
			if err := t.waitRetry(res, policy.Attempts()); err != nil {
				if errors.Is(err, errRetryCancelled) {
					// A retry hook stopped retrying: the step fails.
					res = stepResult{outcome: session.OutcomeFailed, err: res.err}
				} else {
					res = stepResult{outcome: session.OutcomeAborted}
				}
				break
			}
			if res.output {
				if err := t.addSynthetic(textContinue); err != nil {
					res = stepResult{outcome: session.OutcomeFailed, err: err}
					break
				}
			}
		}
		if res.outcome != session.OutcomeCompleted {
			outcome = res.outcome
			if res.outcome == session.OutcomeFailed {
				t.publishError(providerID, model, res.err)
			}
			return
		}
		row, tooMany := nextLengthRow(lengthRow, res.finish)
		lengthRow = row
		if tooMany {
			outcome = session.OutcomeFailed
			t.publishError(providerID, model, outputLimitError(providerID, model))
			return
		}
		if res.finish == provider.FinishLength {
			// The reply was cut at the output limit: ask for smaller pieces
			// and take another step.
			if err := t.addSynthetic(textSplit); err != nil {
				outcome = session.OutcomeFailed
				t.publishError(providerID, model, err)
				return
			}
			continue
		}
		if !res.empty {
			emptyRow = 0
		} else {
			emptyRow++
			if emptyRow >= MaxEmptyInRow {
				outcome = session.OutcomeFailed
				t.publishError(providerID, model, emptyResponseError(providerID, model))
				return
			}
			// Nothing visible came back: ask the model to continue.
			if err := t.addSynthetic(textEmpty); err != nil {
				outcome = session.OutcomeFailed
				t.publishError(providerID, model, err)
				return
			}
			continue
		}
		if len(res.calls) == 0 || wrapUp {
			// The turn would end: steer prompts that arrived during the last
			// step continue it from step 1.
			k, err := t.boundary(providerID, model)
			if err != nil {
				outcome = t.boundaryOutcome(providerID, model, err)
				return
			}
			if k == 0 {
				return
			}
			n = 0 // the loop increment makes it 1
			continue
		}
		// Tool results are recorded in the tool parts of the step message;
		// the next request carries them.
	}
}

// step runs one model request and its tool calls and completes the
// assistant message of the step with the outcome it returns. A wrap-up step
// keeps the tool list, sends tool choice none and ends the request with the
// wrap-up text; tool calls in its answer are not run.
func (t *turn) step(providerID, model string, policy *RetryPolicy, canOverflow, wrapUp bool) stepResult {
	d := t.r.d
	bg := context.Background()
	msgID := session.NewMessageID()
	fail := func(err error) stepResult { return stepResult{outcome: session.OutcomeFailed, err: err} }

	// Instructions are read first: a change since the last step is stored
	// as an update message, which this request's history carries.
	var instr []InstructionFile
	if d.Instructions != nil {
		instr = d.Instructions()
	}
	var env *Environment
	if d.Environment != nil {
		e := d.Environment()
		env = &e
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	entries := InstructionEntries(instr, env, now())
	baseline, err := t.syncInstructions(entries)
	if err != nil {
		return fail(err)
	}
	history, err := d.Store.Messages(bg, d.SessionID)
	if err != nil {
		return fail(err)
	}
	// Messages hidden by a staged revert are not sent to the model.
	affinity := d.SessionID
	if sess, err := d.Store.GetSession(bg, d.SessionID); err == nil {
		history = session.Visible(history, sess.Revert)
		affinity = affinityID(sess)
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
	ag := t.in.Agent
	// The catalog name is not part of ResolvedModel; the family is.
	family := ""
	if t.in.modelInfo != nil {
		family = t.in.modelInfo.Family
	}
	ag.Prompt = promptForModel(ag, providerID, model, "", family)
	req, err := BuildRequest(RequestInput{
		Agent: ag, Model: t.in.Model, Entries: entries, Baseline: baseline, History: history,
		Tools: specs, MaxOut: t.in.MaxOut, Options: t.in.Option, Images: t.in.Images,
	})
	if err != nil {
		return fail(err)
	}
	req.Cache, req.Options = provider.SplitCacheOption(provider.CachePlan{Key: affinity}, req.Options)
	if d.Hooks.Has(hook.Context) {
		specs = t.contextHook(&req, specs)
	}
	if wrapUp {
		// Request only: the wrap-up text is never stored. As the last
		// message it carries the last-message cache mark.
		req.ToolChoice = provider.ToolChoiceNone
		req.Messages = append(req.Messages, provider.Message{Role: provider.RoleAssistant, Text: textWrapUp})
	}
	// OpenCode keeps the turn's reasoning setting on the last step (Req 14).
	// The one exception is the Anthropic family: the wrap-up message is an
	// assistant-role message, and Anthropic rejects a request that ends with
	// an assistant prefill while thinking is on (D6). Only there the
	// wrap-up step is sent without reasoning.
	req.Reasoning = StepEffort(t.in.Reasoning, t.in.reasoningCapable, t.reasoningOff,
		wrapUp && wrapUpNeedsNoReasoning(providerID, model, t.in.modelInfo))
	t.effort = req.Reasoning
	if t.mediaRecoveries > 0 {
		// Earlier recoveries of this turn: the request copy keeps only the
		// newest images.
		req.Messages = LimitMedia(req.Messages, t.mediaKeep)
	}
	req.Info = t.in.modelInfo
	if req.MaxOut == 0 && providerID != "openai" {
		// Main turns send the Output_Limit. No measured count is kept, so
		// the whole request is estimated. OpenAI gets none: its Responses
		// API counts a requested limit against rate limits and the ChatGPT
		// backend rejects it, and OpenCode omits it for the same reasons.
		req.MaxOut = OutputLimitFor(t.in.ContextLimit, t.in.OutputLimit, 0, requestTokens(req), windowHeadroom)
	}
	if err := d.Store.AppendMessage(bg, session.Message{
		ID: msgID, SessionID: d.SessionID, Role: session.RoleAssistant, TurnID: t.id,
		Agent: t.in.Agent.Name, ProviderID: providerID, ModelID: model,
	}); err != nil {
		return fail(err)
	}

	t.steps++
	stepNo := t.steps
	t.publish(event.TypeStepStarted, map[string]any{
		"session_id": d.SessionID, "turn_id": t.id, "message_id": msgID, "step": stepNo,
	})
	sw := &streamWriter{t: t, msgID: msgID, interval: d.Coalesce}
	// The start snapshot is taken while the request is in flight; no tool
	// starts before it exists (or has failed).
	snap := t.startSnapshot()
	// Tools start as their calls arrive, while the stream continues.
	sched := newToolScheduler(t, specs, snap.ready)
	var (
		finish   *provider.Finish
		usage    provider.Usage
		calls    []provider.ToolCall
		streamEr error
		output   bool // a text, reasoning or tool call part arrived
		visible  bool // non-blank text or a tool call arrived
	)
	for part, err := range d.Provider.Stream(t.ctx, req) {
		if err != nil {
			streamEr = err
			break
		}
		switch p := part.(type) {
		case provider.TextDelta:
			output = output || p.Text != ""
			visible = visible || strings.TrimSpace(p.Text) != ""
			sw.delta(session.PartText, p.Text)
		case provider.ReasoningDelta:
			output = output || p.Text != ""
			sw.delta(session.PartReasoning, p.Text)
		case provider.ReasoningEnd:
			output = output || p.Signature != ""
			sw.reasoningEnd(p.Signature)
		case provider.RedactedReasoning:
			output = output || p.Data != ""
			sw.redacted(p.Data)
		case provider.ToolInputStart:
			sw.inputStart(p.ID, p.Name)
		case provider.ToolInputDelta:
			sw.inputDelta(p.ID, p.Text)
		case provider.ToolCall:
			output = true
			visible = true
			calls = append(calls, p)
			if tp := sw.toolCall(p); tp != nil && wrapUp {
				tp.finish(t, "error", "", textToolsOff, nil)
			} else if tp != nil && d.Tools != nil {
				sched.Submit(tp)
			} else if tp != nil {
				tp.finish(t, "error", "", "unknown tool: "+p.Name, nil)
			}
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
	used := stepUsage(usage, finish, t.in.Prices)
	complete := func(r stepResult, reason string) {
		t.finishMessage(msgID, stepNo, r, reason, used, snap.finish(t))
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
	case finish.Reason == provider.FinishUnknown:
		res.outcome, res.err = session.OutcomeFailed, unknownFinishError(providerID, model)
	default:
		res.outcome = session.OutcomeCompleted
	}
	if res.outcome != session.OutcomeCompleted {
		// The stream did not complete: stop the calls it started.
		sched.Cancel()
		sched.Join()
		sw.abandonTools(res.outcome)
		if res.outcome == session.OutcomeFailed && !output && t.getStoreErr() == nil &&
			t.mediaRecoveries < MaxMediaRecoveries && provider.IsMediaLimit(res.err) {
			if n := CountMedia(req.Messages); n > 0 {
				// The attempt shows no error and no finish part.
				t.mediaKeep = mediaKeep(n, t.mediaRecoveries)
				t.mediaRecoveries++
				complete(stepResult{outcome: session.OutcomeCompleted}, "")
				return stepResult{outcome: res.outcome, err: res.err, media: true, msgID: msgID}
			}
		}
		if res.outcome == session.OutcomeFailed && canOverflow && !output && t.getStoreErr() == nil && isOverflow(res.err) {
			est := max(EstimateTokens(FromLastCompaction(history)), requestTokens(req))
			return stepResult{outcome: res.outcome, err: res.err, overflow: true, estimate: est,
				settle: func(r stepResult) { complete(r, "") }}
		}
		if res.outcome == session.OutcomeFailed && t.getStoreErr() == nil && fallbackApplies(res.err, output, t.reasoningOff) {
			// The attempt shows only the reasoning-off notice: no error and
			// no finish part.
			complete(stepResult{outcome: session.OutcomeCompleted}, "")
			return stepResult{outcome: res.outcome, err: res.err, rejected: true, msgID: msgID}
		}
		if res.outcome == session.OutcomeFailed && t.getStoreErr() == nil && retryable(res.err) {
			if delay, ok := policy.Next(res.err); ok {
				// Another attempt follows: the typed error is stored only
				// when retries are used up.
				complete(stepResult{outcome: res.outcome}, "")
				return stepResult{outcome: res.outcome, err: res.err, retry: true, delay: delay, msgID: msgID, output: output}
			}
		}
		complete(res, "")
		return stepResult{outcome: res.outcome, err: res.err}
	}
	reason := string(finish.Reason)
	res.finish = finish.Reason
	res.empty = finish.Reason == provider.FinishStop && !visible
	t.writeFinish(msgID, reason)
	// Wait for every call the stream started. A call the user declined
	// without feedback lets the other calls finish, then ends the turn as
	// aborted.
	declined := sched.Join()
	if t.ctx.Err() != nil {
		sw.abandonTools(session.OutcomeAborted)
		complete(stepResult{outcome: session.OutcomeAborted}, reason)
		return stepResult{outcome: session.OutcomeAborted}
	}
	complete(stepResult{outcome: session.OutcomeCompleted}, reason)
	if declined {
		return stepResult{outcome: session.OutcomeAborted}
	}
	return res
}

// boundary is the inbox step boundary: pending steer items join the turn in
// sequence order, and a compact item among them runs its manual compaction
// once the items before it are delivered. It returns the number of prompts
// delivered. A failed manual compaction does not stop the turn (it is kept
// in manualErr); an abort or a storage error does.
func (t *turn) boundary(providerID, model string) (int, error) {
	n := 0
	for {
		for len(t.manual) > 0 {
			id := t.manual[0]
			t.manual = t.manual[1:]
			err := t.manualCompaction(providerID, model, id)
			if t.ctx.Err() != nil {
				return n, t.ctx.Err()
			}
			t.manualErr = err
		}
		k, err := t.deliverSteer()
		n += k
		if k > 0 {
			t.compactTurn = false
		}
		if err != nil || len(t.manual) == 0 {
			return n, err
		}
	}
}

// boundaryOutcome is the outcome of a turn whose boundary failed with err.
func (t *turn) boundaryOutcome(providerID, model string, err error) string {
	if t.ctx.Err() != nil {
		return session.OutcomeAborted
	}
	t.publishError(providerID, model, err)
	return session.OutcomeFailed
}

// usageRecord is the usage and cost stored on an assistant message.
type usageRecord struct {
	in, out, cacheRead, cacheWrite, reasoning int64
	cost                                      *float64
}

// stepUsage picks the usage of a step: the Finish counts when they report
// any tokens, else the latest Usage part. The cost is computed from prices;
// nil prices give no cost.
func stepUsage(u provider.Usage, f *provider.Finish, prices *session.Prices) usageRecord {
	if f != nil && (f.InputTokens > 0 || f.OutputTokens > 0) {
		u = provider.Usage{InputTokens: f.InputTokens, OutputTokens: f.OutputTokens,
			CacheReadTokens: f.CacheReadTokens, CacheWriteTokens: f.CacheWriteTokens,
			ReasoningTokens: max(f.ReasoningTokens, u.ReasoningTokens)}
	}
	r := usageRecord{in: int64(u.InputTokens), out: int64(u.OutputTokens),
		cacheRead: int64(u.CacheReadTokens), cacheWrite: int64(u.CacheWriteTokens),
		reasoning: int64(u.ReasoningTokens)}
	if prices != nil {
		c := session.MessageCost(*prices, r.in, r.out, r.cacheRead, r.cacheWrite)
		r.cost = &c
	}
	return r
}

// finishMessage completes the step message, then publishes step.ended and,
// when files changed, session.diff.
func (t *turn) finishMessage(msgID string, step int, res stepResult, reason string, u usageRecord, sr snapResult) {
	c := session.Completion{
		Outcome: res.outcome, FinishReason: reason, TokensInput: &u.in, TokensOutput: &u.out,
		TokensCacheRead: &u.cacheRead, TokensCacheWrite: &u.cacheWrite, TokensReasoning: &u.reasoning, Cost: u.cost,
		SnapshotStart: string(sr.start), SnapshotEnd: string(sr.end), ChangedFiles: sr.changed,
	}
	if res.err != nil {
		var pe *provider.Error
		if errors.As(res.err, &pe) {
			c.Error = mustJSON(pe)
		} else {
			c.Error = mustJSON(map[string]string{"message": res.err.Error()})
		}
	}
	err := t.r.d.Store.CompleteMessage(context.Background(), msgID, c)
	t.setStoreErr(err)
	ended := map[string]any{
		"session_id": t.r.d.SessionID, "turn_id": t.id, "message_id": msgID, "step": step,
		"finish_reason": reason, "tokens_input": u.in, "tokens_output": u.out,
		"tokens_cache_read": u.cacheRead, "tokens_cache_write": u.cacheWrite,
	}
	if u.cost != nil {
		ended["cost"] = *u.cost
	}
	t.publish(event.TypeStepEnded, ended)
	if err == nil && len(sr.changed) > 0 {
		t.publishDiff(msgID, sr)
	}
}

// publish sends a ring event when the runner has a bus.
func (t *turn) publish(typ string, v any) {
	if bus := t.r.d.Bus; bus != nil {
		_, _ = bus.PublishJSON(typ, v)
	}
}

// errRetryCancelled is returned by waitRetry when a retry hook cancelled
// the retry.
var errRetryCancelled = errors.New("retry cancelled by a hook")

// waitRetry fires the retry hook, publishes session.retry for the failed
// attempt res and waits out its delay. A hook may change the delay or
// cancel the retry (errRetryCancelled). It returns ctx.Err() when the turn
// is aborted meanwhile.
func (t *turn) waitRetry(res stepResult, attempt int) error {
	d := t.r.d
	delay := res.delay
	if d.Hooks.Has(hook.Retry) {
		edit := &hook.RetryEdit{Attempt: attempt, Err: res.err, Delay: delay}
		_ = d.Hooks.Fire(t.ctx, &hook.Event{Point: hook.Retry, SessionID: d.SessionID, Agent: t.in.Agent.Name, Retry: edit})
		if edit.Cancel {
			return errRetryCancelled
		}
		delay = max(edit.Delay, 0)
	}
	if d.Bus != nil {
		payload := map[string]any{
			"session_id": d.SessionID, "message_id": res.msgID, "attempt": attempt,
			"delay_ms": delay.Milliseconds(), "at": clockNow(d.Clock).Add(delay).UnixMilli(),
		}
		var pe *provider.Error
		if errors.As(res.err, &pe) {
			payload["error"] = pe
		} else if res.err != nil {
			payload["error"] = map[string]string{"message": res.err.Error()}
		}
		_, _ = d.Bus.PublishJSON(event.TypeSessionRetry, payload)
	}
	return d.Clock.Sleep(t.ctx, delay)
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

// addReasoningNotice stores the reasoning-off notice part on the rejected
// attempt msgID (Req 4.3).
func (t *turn) addReasoningNotice(msgID string, err error) error {
	msg := ""
	var pe *provider.Error
	if errors.As(err, &pe) {
		msg = pe.Message
	}
	return t.r.d.Store.UpsertPart(context.Background(), session.Part{
		ID: session.NewPartID(), MessageID: msgID, Type: session.PartNotice,
		Data: mustJSON(map[string]string{"kind": "reasoning_off", "text": noticeText(msg)}),
	})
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
// It reports true when the user declined the call without feedback (or the
// turn was aborted while the permission request was pending); the step then
// ends the turn after the other calls have settled.
func (t *turn) runTool(ctx context.Context, tp *liveTool, specs []provider.ToolSpec) (declined bool) {
	c := tp.call
	known := false
	for _, s := range specs {
		if s.Name == c.Name {
			known = true
			break
		}
	}
	switch {
	case !known:
		tp.finish(t, "error", "", "unknown tool: "+c.Name, nil)
		return false
	case !t.in.Agent.ToolEnabled(c.Name):
		tp.finish(t, "error", "", "tool "+c.Name+" is not enabled for agent "+t.in.Agent.Name, nil)
		return false
	}
	tp.start(t)
	scope := t.r.callScope(t.in.Agent.Permissions)
	scope.Agent = t.in.Agent.Name
	scope.Model, scope.Reasoning = t.in.Model, t.effort
	ctx = WithCallScope(ctx, scope)
	live := newDeltaCoalescer(outputDeltaInterval, func(d string) { tp.publishOutput(t, d) })
	out, err := t.r.d.Tools.Run(ctx, c, func(meta map[string]any) {
		if d, ok := meta[outputDeltaKey].(string); ok {
			live.Add(d)
			meta = withoutKey(meta, outputDeltaKey)
		}
		tp.progress(t, meta)
	})
	live.Close()
	if out.Spill != nil {
		tp.mu.Lock()
		tp.spill = out.Spill
		tp.mu.Unlock()
	}
	switch {
	case errors.Is(err, ErrRejected):
		// Also covers an abort while the permission request was pending.
		tp.finish(t, "error", "", declinedText, out.Metadata)
		return true
	case ctx.Err() != nil:
		tp.finish(t, "error", "", "aborted", out.Metadata)
	case err != nil:
		tp.finish(t, "error", "", err.Error(), out.Metadata)
	default:
		tp.finish(t, "completed", out.Text, "", out.Metadata)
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
	// inputs holds the calls whose input is streaming, by call id. The part
	// id is chosen at the start so the tool.input.* events and the tool part
	// created at the complete call share it.
	inputs    map[string]string
	inputSeen map[string]bool // call ids that had a tool.input.started
}

// inputStart publishes tool.input.started for a call whose arguments are
// streaming. A repeated or already complete call id is ignored.
func (w *streamWriter) inputStart(callID, name string) {
	if w.inputSeen[callID] || w.tools[callID] != nil {
		return
	}
	if w.inputs == nil {
		w.inputs, w.inputSeen = map[string]string{}, map[string]bool{}
	}
	partID := session.NewPartID()
	w.inputs[callID], w.inputSeen[callID] = partID, true
	w.t.publish(event.TypeToolInputStarted, map[string]any{
		"session_id": w.t.r.d.SessionID, "message_id": w.msgID, "part_id": partID, "call_id": callID, "tool": name,
	})
}

// inputDelta publishes an argument increment of an open call; it is
// ephemeral like the text deltas.
func (w *streamWriter) inputDelta(callID, text string) {
	partID, ok := w.inputs[callID]
	if !ok || text == "" {
		return
	}
	if bus := w.t.r.d.Bus; bus != nil {
		_ = bus.PublishEphemeralJSON(event.TypeToolInputDelta, map[string]any{
			"session_id": w.t.r.d.SessionID, "message_id": w.msgID, "part_id": partID, "call_id": callID, "delta": text,
		})
	}
}

// inputEnd publishes tool.input.ended and closes the call's input.
func (w *streamWriter) inputEnd(callID, partID string) {
	delete(w.inputs, callID)
	w.t.publish(event.TypeToolInputEnded, map[string]any{
		"session_id": w.t.r.d.SessionID, "message_id": w.msgID, "part_id": partID, "call_id": callID,
	})
}

func (w *streamWriter) delta(typ, text string) {
	if text == "" {
		return
	}
	if w.cur == nil || w.cur.typ != typ {
		w.cur.close() // a reasoning block ends where the next part begins
		w.cur = w.newText(typ)
	}
	// The first append commits the part, so message.part.updated for a new
	// part goes out before its first delta.
	w.cur.append(text)
	evType := event.TypeTextDelta
	if typ == session.PartReasoning {
		evType = event.TypeReasoningDelta
	}
	if bus := w.t.r.d.Bus; bus != nil {
		_ = bus.PublishEphemeralJSON(evType, map[string]any{
			"session_id": w.t.r.d.SessionID, "message_id": w.msgID, "part_id": w.cur.id, "delta": text,
		})
	}
}

// reasoningEnd stores sig on the open reasoning part, sets its time_end and
// closes it, so the next ReasoningDelta opens a new part (Req 5.3, 5.8,
// 5.9). A signed block that streamed no text still gets its own part, with
// empty text, so the signature can be replayed.
func (w *streamWriter) reasoningEnd(sig string) {
	if w.cur == nil || w.cur.typ != session.PartReasoning {
		if sig == "" {
			return
		}
		w.cur.close()
		w.cur = w.newText(session.PartReasoning)
	}
	p := w.cur
	w.cur = nil
	p.mu.Lock()
	if p.startMs == 0 {
		p.startMs = time.Now().UnixMilli()
	}
	p.signature = sig
	if p.endMs == 0 {
		p.endMs = max(time.Now().UnixMilli(), p.startMs)
	}
	p.dirty = true
	p.mu.Unlock()
	p.close()
}

// redacted stores one redacted Reasoning_Part: data {"text":"",
// "redacted":true,"time_start":now,"time_end":now}, secret
// {"redacted_data": data}. It closes the open part first (Req 5.5, 5.8).
func (w *streamWriter) redacted(data string) {
	w.cur.close()
	w.cur = nil
	if data == "" {
		return
	}
	p := w.newText(session.PartReasoning)
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().UnixMilli()
	p.startMs, p.endMs = now, now
	p.redacted, p.redactedData = true, data
	p.commitLocked()
}

// newText registers a new text or reasoning part in arrival order.
func (w *streamWriter) newText(typ string) *liveText {
	p := &liveText{t: w.t, id: session.NewPartID(), msgID: w.msgID, typ: typ, interval: w.interval}
	w.texts = append(w.texts, p)
	return p
}

// toolCall creates the pending part of a call in arrival order and returns
// it. A repeated call id returns nil.
func (w *streamWriter) toolCall(c provider.ToolCall) *liveTool {
	w.cur.close()
	w.cur = nil
	if w.tools == nil {
		w.tools = map[string]*liveTool{}
	}
	if _, dup := w.tools[c.ID]; dup && c.ID != "" {
		return nil
	}
	// A call without streamed input gets a synthesized start here; either
	// way the input ends once the part exists.
	partID, streamed := w.inputs[c.ID]
	if !streamed {
		w.inputStart(c.ID, c.Name)
		if partID, streamed = w.inputs[c.ID]; !streamed {
			partID = session.NewPartID()
		}
	}
	tp := &liveTool{id: partID, msgID: w.msgID, call: c, status: "pending"}
	w.tools[c.ID] = tp
	w.order = append(w.order, tp)
	tp.commit(w.t)
	if streamed {
		w.inputEnd(c.ID, partID)
	}
	return tp
}

func (w *streamWriter) close() {
	// Inputs whose call never completed (the stream ended or failed first)
	// still end, so no client keeps a call in "preparing".
	open := make([]string, 0, len(w.inputs))
	for id := range w.inputs {
		open = append(open, id)
	}
	sort.Strings(open)
	for _, id := range open {
		w.inputEnd(id, w.inputs[id])
	}
	for _, p := range w.texts {
		p.close()
	}
}

// abandonTools marks tool parts that never finished.
func (w *streamWriter) abandonTools(outcome string) {
	for _, tp := range w.order {
		if st := tp.state(); st == "pending" || st == "running" {
			msg := "aborted"
			if outcome == session.OutcomeFailed {
				msg = "the turn failed before the tool ran"
			}
			tp.finish(w.t, "error", "", msg, nil)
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
	// startMs and endMs (ms epoch) are recorded for reasoning parts only;
	// endMs is zero while the block is open.
	startMs, endMs int64
	// signature is the Thinking_Signature of a reasoning part; redacted and
	// redactedData mark a redacted thinking block. They are stored in
	// Part.Secret, which is never published.
	signature    string
	redacted     bool
	redactedData string
}

func (p *liveText) append(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.startMs == 0 {
		p.startMs = time.Now().UnixMilli()
	}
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
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.typ == session.PartReasoning && p.endMs == 0 && p.created {
		p.endMs = max(time.Now().UnixMilli(), p.startMs)
		p.dirty = true
	}
	if p.dirty {
		p.commitLocked()
	}
}

func (p *liveText) commitLocked() {
	data := map[string]any{"text": p.text.String()}
	if p.typ == session.PartReasoning {
		data["time_start"] = p.startMs
		if p.endMs != 0 {
			data["time_end"] = p.endMs
		}
		if p.redacted {
			data["redacted"] = true
		}
	}
	part := session.Part{
		ID: p.id, MessageID: p.msgID, Type: p.typ,
		Data: mustJSON(data),
	}
	// A nil Secret keeps the stored one, so a commit before the signature
	// arrives never clears it.
	if p.signature != "" || p.redactedData != "" {
		part.Secret = &session.PartSecret{Signature: p.signature, RedactedData: p.redactedData}
	}
	err := p.t.r.d.Store.UpsertPart(context.Background(), part)
	p.t.setStoreErr(err)
	p.created, p.dirty, p.last = true, false, time.Now()
}

// liveTool is the part of one tool call; it links call and result by call
// id. After Submit only its goroutine and the tool's progress callback write
// it, so every access holds mu.
type liveTool struct {
	id, msgID string
	call      provider.ToolCall

	mu       sync.Mutex
	status   string
	output   string
	errText  string
	metadata map[string]any
	spill    map[string]any // the saved full output when it was cut
	start_   int64
	end_     int64
}

func (tp *liveTool) state() string {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	return tp.status
}

func (tp *liveTool) commit(t *turn) {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	tp.commitLocked(t)
}

func (tp *liveTool) commitLocked(t *turn) {
	data := map[string]any{"tool": tp.call.Name, "input": json.RawMessage(tp.input()), "status": tp.status}
	if tp.output != "" {
		data["output"] = tp.output
	}
	if tp.errText != "" {
		data["error"] = tp.errText
	}
	if len(tp.metadata) > 0 {
		data["metadata"] = tp.metadata
	}
	if tp.spill != nil {
		data["spill"] = tp.spill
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
	tp.mu.Lock()
	defer tp.mu.Unlock()
	tp.status, tp.start_ = "running", time.Now().UnixMilli()
	tp.commitLocked(t)
}

// publishOutput publishes a chunk of live tool output; it is ephemeral.
func (tp *liveTool) publishOutput(t *turn, delta string) {
	if bus := t.r.d.Bus; bus != nil {
		_ = bus.PublishEphemeralJSON(event.TypeToolOutputDelta, map[string]any{
			"session_id": t.r.d.SessionID, "message_id": tp.msgID, "part_id": tp.id, "delta": delta,
		})
	}
}

func withoutKey(m map[string]any, key string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}

// progress merges metadata published while the call runs.
func (tp *liveTool) progress(t *turn, meta map[string]any) {
	if len(meta) == 0 {
		return
	}
	tp.mu.Lock()
	defer tp.mu.Unlock()
	if tp.status != "running" {
		return
	}
	tp.mergeLocked(meta)
	tp.commitLocked(t)
}

func (tp *liveTool) mergeLocked(meta map[string]any) {
	if len(meta) == 0 {
		return
	}
	if tp.metadata == nil {
		tp.metadata = map[string]any{}
	}
	for k, v := range meta {
		tp.metadata[k] = v
	}
}

// finish records the result once; a later finish is ignored.
func (tp *liveTool) finish(t *turn, status, output, errText string, meta map[string]any) {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	if tp.status == "completed" || tp.status == "error" {
		return
	}
	tp.status, tp.output, tp.errText, tp.end_ = status, output, errText, time.Now().UnixMilli()
	tp.mergeLocked(meta)
	tp.commitLocked(t)
}

// contextHook lets context handlers change the system blocks and the tools
// of a request. It returns the tools that may be called in the step: a
// removed tool is neither offered nor run.
func (t *turn) contextHook(req *provider.Request, specs []provider.ToolSpec) []provider.ToolSpec {
	edit := &hook.ContextEdit{Model: req.Model, System: append([]string(nil), req.System...)}
	for _, s := range req.Tools {
		edit.Tools = append(edit.Tools, hook.ContextTool{Name: s.Name, Description: s.Description})
	}
	_ = t.r.d.Hooks.Fire(t.ctx, &hook.Event{Point: hook.Context, SessionID: t.r.d.SessionID, Agent: t.in.Agent.Name, Context: edit})
	req.System = edit.System
	keep := map[string]string{}
	for _, c := range edit.Tools {
		if !c.Remove {
			keep[c.Name] = c.Description
		}
	}
	var tools []provider.ToolSpec
	for _, s := range req.Tools {
		if d, ok := keep[s.Name]; ok {
			s.Description = d
			tools = append(tools, s)
		}
	}
	req.Tools = tools
	var callable []provider.ToolSpec
	for _, s := range specs {
		if _, ok := keep[s.Name]; ok {
			callable = append(callable, s)
		}
	}
	return callable
}

// wrapUpNeedsNoReasoning reports that the wrap-up step of the model must be
// sent without reasoning: the model is in the Anthropic family, which rejects
// a trailing assistant message with thinking on.
func wrapUpNeedsNoReasoning(providerID, model string, info *provider.ModelInfo) bool {
	if info != nil && info.Family == FamilyAnthropic {
		return true
	}
	return ModelFamily(providerID, model) == FamilyAnthropic
}
