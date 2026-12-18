package agent

import (
	"context"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// summaryMaxOut limits the length of a generated summary in tokens.
const summaryMaxOut = 4096

// Compaction sizes. Without a configured reserve the Ceiling keeps
// ReserveShare of the window free, and at least ReserveMin tokens on windows
// of 2·ReserveMin or more. A compaction for a model whose window is unknown
// aims at the Ceiling of an UnknownWindow window.
const (
	ReserveMin        = 16_000
	ReserveShare      = 0.15
	UnknownWindow     = 200_000
	DefaultKeepTokens = 15_000
)

// CompactionSettings are the compaction.* keys of the configuration.
type CompactionSettings struct {
	// Auto turns automatic compaction on (compaction.auto).
	Auto bool
	// Reserve is compaction.reserve_tokens; nil keeps the computed reserve.
	Reserve *Reserve
	// KeepTokens is the size of the verbatim tail (compaction.keep_tokens).
	KeepTokens int
	// Precompute writes summaries in the background (compaction.precompute).
	Precompute bool
}

// Reserve is a configured buffer below the window: a token count, or a
// percentage of the window when Percent is above 0.
type Reserve struct {
	Tokens  int
	Percent float64 // "10%" gives 10
}

// tokens returns the reserve for a window of w tokens.
func (r Reserve) tokens(w int) int {
	if r.Percent > 0 {
		return int(math.Floor(float64(w) * r.Percent / 100))
	}
	return r.Tokens
}

// DefaultCompaction is used when Deps.Compaction is nil.
var DefaultCompaction = CompactionSettings{Auto: true, KeepTokens: DefaultKeepTokens}

// Ceiling returns the largest request before automatic compaction for a
// context window of window tokens: the window minus the configured reserve
// when that is smaller than the window, else the window minus the larger of
// ⌊ReserveShare·window⌋ and ReserveMin (ReserveMin only for windows of at
// least 2·ReserveMin). An unknown window (0 or less) gives +Inf, which means
// no automatic compaction.
func (s CompactionSettings) Ceiling(window int) float64 {
	if window <= 0 {
		return math.Inf(1)
	}
	if s.Reserve != nil {
		if r := s.Reserve.tokens(window); r < window {
			return float64(window - r)
		}
	}
	reserve := int(math.Floor(float64(window) * ReserveShare))
	if window >= 2*ReserveMin && reserve < ReserveMin {
		reserve = ReserveMin
	}
	return float64(window - reserve)
}

// Cap returns the size a compaction aims at: the Ceiling of the window, or
// the Ceiling of an UnknownWindow window when the window is unknown.
func (s CompactionSettings) Cap(window int) int {
	c := s.Ceiling(window)
	if math.IsInf(c, 1) {
		c = s.Ceiling(UnknownWindow)
	}
	return int(c)
}

// tailStart returns the index of the first message kept verbatim: the
// earliest message boundary such that the messages from there to the end
// estimate at most keep tokens, never after the latest user message. A tool
// call and its result live in one message, so a boundary never splits them.
// It returns 0 when the whole history fits, and len(h.messages) when there
// is no user message.
func tailStart(h CompactedHistory, keep int) int {
	u := lastUser(h)
	if u < 0 {
		return len(h.messages)
	}
	i, size := len(h.messages), 0
	for i > 0 {
		size += contentBytes(h.messages[i-1])
		if size/4 > keep {
			break
		}
		i--
	}
	return min(i, u)
}

const summarySystem = "You summarise a conversation between a user and a coding assistant so that the " +
	"assistant can continue the work with only your summary. Keep: the user's goals and constraints, " +
	"decisions made, files read or changed (with paths), commands run and their important results, " +
	"errors and how they were handled, and what remains to be done. Be concise and factual. " +
	"Answer with the summary only."

const summaryAsk = "Summarise the conversation above as instructed."

// EstimateTokens estimates the size of the next request for the history the
// model sees: the input tokens reported for the previous request plus
// len(bytes)/4 for everything stored since. Without a reported count the
// whole history is estimated by bytes.
func EstimateTokens(h CompactedHistory) int {
	base, from := 0, 0
	found := false
	for i := len(h.messages) - 1; i >= 0; i-- {
		m := h.messages[i].Message
		if m.Role == session.RoleAssistant && m.TokensInput != nil && *m.TokensInput > 0 {
			base, from, found = int(*m.TokensInput), i, true
			break
		}
	}
	n := 0
	if !found {
		n = len(h.Summary)
	}
	for _, m := range h.messages[from:] {
		n += contentBytes(m)
	}
	return base + n/4
}

// contentBytes counts the bytes of the parts that are sent to the model.
func contentBytes(m session.MessageWithParts) int {
	n := 0
	for _, p := range m.Parts {
		switch p.Type {
		case session.PartText, session.PartTool, session.PartAttachment:
			n += len(p.Data)
		}
	}
	return n
}

// Reasons of a compaction. Overflow recovery is reported as auto.
const (
	CompactAuto   = "auto"
	CompactManual = "manual"
)

// OverflowShare is the share of a rejected request's estimate that the
// overflow compaction aims at.
const OverflowShare = 0.85

// ShrinkSteps are the targets of a summary request that the provider rejects
// as too long, as shares of the first rejected size. After the last one the
// compaction fails.
var ShrinkSteps = []float64{0.85, 0.70, 0.50, 0.35}

// errNothingToCompact means no message precedes the tail.
var errNothingToCompact = errors.New("agent: nothing to compact yet")

// compactJob describes one compaction.
type compactJob struct {
	reason  string // CompactAuto or CompactManual
	inboxID string // the compact item of a manual compaction
	// budget is the size the summary request aims at; 0 uses the Cap.
	budget int
	// force skips the Ceiling check of an automatic compaction (overflow).
	force bool
}

func (t *turn) compaction() CompactionSettings {
	if t.r.d.Compaction != nil {
		return *t.r.d.Compaction
	}
	return DefaultCompaction
}

// compact runs the automatic compaction of a step when the estimate of the
// next request is above the Ceiling.
func (t *turn) compact(ctx context.Context, providerID, model string, history []session.MessageWithParts) ([]session.MessageWithParts, error) {
	out, err := t.compactWith(ctx, providerID, model, history, compactJob{reason: CompactAuto})
	if errors.Is(err, errNothingToCompact) {
		return history, nil
	}
	return out, err
}

// compactWith summarises the history before the tail. An automatic
// compaction needs compaction.auto and, unless forced, an estimate above
// the Ceiling; otherwise history is returned unchanged. The tail (at most
// KeepTokens, starting no later than the latest user message) stays
// verbatim. It stores the summary as a compaction part, publishes the
// compaction.* events and returns the history reloaded from the store. It
// fails with errNothingToCompact when nothing precedes the tail.
func (t *turn) compactWith(ctx context.Context, providerID, model string, history []session.MessageWithParts, job compactJob) ([]session.MessageWithParts, error) {
	cs := t.compaction()
	if job.reason != CompactManual && !cs.Auto {
		return history, nil
	}
	h := FromLastCompaction(history)
	if job.reason == CompactAuto && !job.force {
		if est := EstimateTokens(h); float64(est) <= cs.Ceiling(t.in.ContextLimit) {
			// Not due (an unknown window gives +Inf: never due).
			t.maybePrecompute(h, est, providerID, model)
			return history, nil
		}
	}
	i := tailStart(h, cs.KeepTokens)
	if i <= 0 || i > len(h.messages) {
		if job.reason == CompactManual || job.force {
			t.publishCompaction(event.TypeCompactionFailed, job, "", errNothingToCompact)
		}
		return history, errNothingToCompact
	}
	target := cs.Cap(t.in.ContextLimit)
	if job.budget > 0 {
		target = min(target, job.budget)
	}
	t.publishCompaction(event.TypeCompactionStarted, job, "", nil)
	summary, through, err := t.pickSummary(ctx, h, i, target, job)
	var out []session.MessageWithParts
	var carrierID string
	if err == nil {
		out, carrierID, err = t.storeSummary(providerID, model, summary, through)
	}
	if err != nil {
		t.publishCompaction(event.TypeCompactionFailed, job, "", err)
		return nil, err
	}
	t.publishCompaction(event.TypeCompactionEnded, job, carrierID, nil)
	return out, nil
}

// pickSummary returns the summary of a compaction and the id of the last
// message it covers. It takes the held background summary of the session;
// an automatic compaction that is not an overflow recovery uses it when it
// still fits (see usePrecomputed). Otherwise it summarises h.messages[:i].
func (t *turn) pickSummary(ctx context.Context, h CompactedHistory, i, target int, job compactJob) (string, string, error) {
	if p := t.r.takePrecompute(); p != nil {
		if job.reason != CompactAuto || job.force || !t.compaction().Precompute {
			p.cancel()
		} else if s, through, ok, err := t.usePrecomputed(ctx, p, h, target); err != nil {
			return "", "", err
		} else if ok {
			return s, through, nil
		}
	}
	s, err := t.summarise(ctx, h.Summary, h.messages[:i], target)
	return s, h.messages[i-1].Message.ID, err
}

// storeSummary stores summary, which covers the history through the
// message through, on a new assistant message. It returns the reloaded
// history and the message id.
func (t *turn) storeSummary(providerID, model, summary, through string) ([]session.MessageWithParts, string, error) {
	d := t.r.d
	carrier := session.Message{
		ID: session.NewMessageID(), SessionID: d.SessionID, Role: session.RoleAssistant,
		TurnID: t.id, Agent: t.in.Agent.Name, ProviderID: providerID, ModelID: model,
		Outcome: session.OutcomeCompleted,
	}
	if err := d.Store.AppendMessage(context.Background(), carrier); err != nil {
		return nil, "", err
	}
	if err := d.Store.UpsertPart(context.Background(), session.Part{
		ID: session.NewPartID(), MessageID: carrier.ID, Type: session.PartCompaction,
		Data: mustJSON(compactionData{Summary: summary, ThroughMessageID: through}),
	}); err != nil {
		return nil, "", err
	}
	out, err := d.Store.Messages(context.Background(), d.SessionID)
	return out, carrier.ID, err
}

func (t *turn) publishCompaction(typ string, job compactJob, messageID string, err error) {
	if t.r.d.Bus == nil {
		return
	}
	data := map[string]any{"session_id": t.r.d.SessionID, "reason": job.reason}
	if job.inboxID != "" {
		data["inbox_id"] = job.inboxID
	}
	if messageID != "" {
		data["message_id"] = messageID
	}
	if err != nil {
		var pe *provider.Error
		if errors.As(err, &pe) {
			data["error"] = pe
		} else {
			data["error"] = map[string]string{"message": err.Error()}
		}
	}
	_, _ = t.r.d.Bus.PublishJSON(typ, data)
}

// manualCompaction runs the compaction asked by the compact item inboxID on
// the visible history of the session.
func (t *turn) manualCompaction(providerID, model, inboxID string) error {
	history, err := t.visibleHistory()
	if err != nil {
		return err
	}
	_, err = t.compactWith(t.ctx, providerID, model, history, compactJob{reason: CompactManual, inboxID: inboxID})
	return err
}

// recoverOverflow compacts once after the provider rejected a step request
// of about estimate tokens as too long: it aims at the lesser of the Cap
// and OverflowShare of the estimate.
func (t *turn) recoverOverflow(providerID, model string, estimate int) error {
	history, err := t.visibleHistory()
	if err != nil {
		return err
	}
	budget := t.compaction().Cap(t.in.ContextLimit)
	if b := int(math.Floor(float64(estimate) * OverflowShare)); b > 0 && b < budget {
		budget = b
	}
	_, err = t.compactWith(t.ctx, providerID, model, history, compactJob{reason: CompactAuto, budget: budget, force: true})
	return err
}

// visibleHistory loads the messages the model sees: those hidden by a
// staged revert are left out.
func (t *turn) visibleHistory() ([]session.MessageWithParts, error) {
	d := t.r.d
	bg := context.Background()
	history, err := d.Store.Messages(bg, d.SessionID)
	if err != nil {
		return nil, err
	}
	if sess, err := d.Store.GetSession(bg, d.SessionID); err == nil {
		history = session.Visible(history, sess.Revert)
	}
	return history, nil
}

// isOverflow reports whether err is a context overflow.
func isOverflow(err error) bool {
	var pe *provider.Error
	return errors.As(err, &pe) && pe.Kind == provider.KindContextOverflow
}

// requestBytes counts the bytes of a request that reach the model.
func requestBytes(req provider.Request) int {
	n := 0
	for _, s := range req.System {
		n += len(s)
	}
	for _, m := range req.Messages {
		n += len(m.Text)
		for _, c := range m.ToolCalls {
			n += len(c.Name) + len(c.Arguments)
		}
	}
	for _, s := range req.Tools {
		n += len(s.Name) + len(s.Description) + len(mustJSON(s.Schema))
	}
	return n
}

// requestTokens estimates a request at len(bytes)/4.
func requestTokens(req provider.Request) int { return requestBytes(req) / 4 }

// conversationTokens estimates the conversation of a summary request: its
// messages without the closing ask. The fixed instructions are not counted,
// so the targets measure what a shrink can remove.
func conversationTokens(req provider.Request) int { return conversationBytes(req) / 4 }

func conversationBytes(req provider.Request) int {
	if len(req.Messages) == 0 {
		return 0
	}
	return requestBytes(provider.Request{Messages: req.Messages[:len(req.Messages)-1]})
}

// summarise asks the model of the turn for a summary of msgs, continuing
// from an earlier summary when there is one. The request aims at target
// tokens. When the provider rejects it as too long, the next attempt aims at
// the next share in ShrinkSteps of the first rejected size; after the last
// share the error is returned.
func (t *turn) summarise(ctx context.Context, prior string, msgs []session.MessageWithParts, target int) (string, error) {
	rejected := 0
	for k := 0; ; k++ {
		req, ok := t.summaryRequest(prior, msgs, target)
		if !ok {
			return "", errors.New("agent: the compaction request cannot be made small enough")
		}
		s, err := t.sendSummary(ctx, req)
		if err == nil || !isOverflow(err) || k == len(ShrinkSteps) {
			return s, err
		}
		if rejected == 0 {
			rejected = max(conversationTokens(req), 1)
		}
		target = int(math.Floor(float64(rejected) * ShrinkSteps[k]))
	}
}

const (
	transcriptHead = "Transcript of the conversation (older parts may be left out):\n"
	transcriptCut  = "[earlier part left out]\n"
)

// summaryRequest builds a summary request whose conversation (see
// conversationTokens) is at most target tokens. The messages go out as they
// are when they fit; otherwise they are written as one transcript whose
// oldest part is cut. It reports false when not even the earlier summary
// fits.
func (t *turn) summaryRequest(prior string, msgs []session.MessageWithParts, target int) (provider.Request, bool) {
	ask := provider.Message{Role: provider.RoleUser, Text: summaryAsk}
	req := provider.Request{
		Model:    t.in.Model,
		System:   []string{summarySystem},
		Messages: append(toProviderMessages(prior, msgs), ask),
		MaxOut:   summaryMaxOut,
		Options:  t.in.Option,
	}
	if target <= 0 || conversationTokens(req) <= target {
		return req, true
	}
	req.Messages = append(toProviderMessages(prior, nil), provider.Message{Role: provider.RoleUser}, ask)
	room := target*4 - conversationBytes(req) - len(transcriptHead)
	text := transcript(toProviderMessages("", msgs))
	if len(text) > room {
		room -= len(transcriptCut)
		if room <= 0 {
			return provider.Request{}, false
		}
		cut := len(text) - room
		for cut < len(text) && !utf8.RuneStart(text[cut]) {
			cut++
		}
		text = transcriptCut + text[cut:]
	}
	req.Messages[len(req.Messages)-2].Text = transcriptHead + text
	return req, true
}

// transcript writes messages as plain text, one entry per message.
func transcript(msgs []provider.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		switch {
		case m.Role == provider.RoleUser:
			b.WriteString("User: " + m.Text + "\n")
		case m.ToolCallID != "":
			b.WriteString("Tool result: " + m.Text + "\n")
		default:
			if m.Text != "" {
				b.WriteString("Assistant: " + m.Text + "\n")
			}
			for _, c := range m.ToolCalls {
				b.WriteString("Tool call " + c.Name + ": " + string(c.Arguments) + "\n")
			}
		}
	}
	return b.String()
}

// sendSummary streams one summary request and returns its text.
func (t *turn) sendSummary(ctx context.Context, req provider.Request) (string, error) {
	var b strings.Builder
	var finish *provider.Finish
	for part, err := range t.r.d.Provider.Stream(ctx, req) {
		if err != nil {
			return "", err
		}
		switch p := part.(type) {
		case provider.TextDelta:
			b.WriteString(p.Text)
		case provider.Finish:
			f := p
			finish = &f
		}
		if finish != nil {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if finish == nil || finish.Reason == provider.FinishError {
		return "", errors.New("agent: compaction summary was not completed")
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		return "", errors.New("agent: compaction summary is empty")
	}
	return s, nil
}
