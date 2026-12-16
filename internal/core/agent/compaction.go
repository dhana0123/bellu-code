package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// DefaultReserveTokens is compaction.reserve_tokens when it is not set.
const DefaultReserveTokens = 20000

// summaryMaxOut limits the length of a generated summary in tokens.
const summaryMaxOut = 4096

// CompactionSettings are the compaction.* keys of the configuration.
type CompactionSettings struct {
	// Auto turns automatic compaction on.
	Auto bool
	// ReserveTokens is kept free below the context limit; 0 uses
	// DefaultReserveTokens.
	ReserveTokens int
}

// DefaultCompaction is used when Deps.Compaction is nil: automatic, 20,000
// tokens reserved.
var DefaultCompaction = CompactionSettings{Auto: true, ReserveTokens: DefaultReserveTokens}

const summarySystem = "You summarise a conversation between a user and a coding assistant so that the " +
	"assistant can continue the work with only your summary. Keep: the user's goals and constraints, " +
	"decisions made, files read or changed (with paths), commands run and their important results, " +
	"errors and how they were handled, and what remains to be done. Be concise and factual. " +
	"Answer with the summary only."

const summaryAsk = "Summarise the conversation above as instructed."

// Threshold is the estimated token count above which history is compacted:
// the context limit minus the reserve. The reserve is capped by the model
// output limit when that is known. A limit of 0 (unknown) gives 0 and means
// no compaction.
func (s CompactionSettings) Threshold(contextLimit, outputLimit int) int {
	if contextLimit <= 0 {
		return 0
	}
	reserve := s.ReserveTokens
	if reserve <= 0 {
		reserve = DefaultReserveTokens
	}
	if outputLimit > 0 && reserve > outputLimit {
		reserve = outputLimit
	}
	if t := contextLimit - reserve; t > 0 {
		return t
	}
	return 0
}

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

// compact summarises everything before the latest user message when the
// estimate of the next request is above the threshold. It stores the summary
// as a compaction part and returns the history reloaded from the store. The
// latest user message is not changed. It returns history unchanged when no
// compaction is due or nothing precedes the latest user message.
func (t *turn) compact(ctx context.Context, providerID, model string, history []session.MessageWithParts) ([]session.MessageWithParts, error) {
	d := t.r.d
	cs := DefaultCompaction
	if d.Compaction != nil {
		cs = *d.Compaction
	}
	limit := cs.Threshold(t.in.ContextLimit, t.in.OutputLimit)
	if !cs.Auto || limit == 0 {
		return history, nil
	}
	h := FromLastCompaction(history)
	if EstimateTokens(h) <= limit {
		return history, nil
	}
	u := lastUser(h)
	if u <= 0 {
		return history, nil
	}
	through := h.messages[u-1].Message.ID
	summary, err := t.summarise(ctx, h.Summary, h.messages[:u])
	if err != nil {
		return nil, err
	}
	carrier := session.Message{
		ID: session.NewMessageID(), SessionID: d.SessionID, Role: session.RoleAssistant,
		TurnID: t.id, Agent: t.in.Agent.Name, ProviderID: providerID, ModelID: model,
		Outcome: session.OutcomeCompleted,
	}
	if err := d.Store.AppendMessage(context.Background(), carrier); err != nil {
		return nil, err
	}
	if err := d.Store.UpsertPart(context.Background(), session.Part{
		ID: session.NewPartID(), MessageID: carrier.ID, Type: session.PartCompaction,
		Data: mustJSON(compactionData{Summary: summary, ThroughMessageID: through}),
	}); err != nil {
		return nil, err
	}
	return d.Store.Messages(context.Background(), d.SessionID)
}

// summarise asks the model of the turn for a summary of msgs, continuing
// from an earlier summary when there is one.
func (t *turn) summarise(ctx context.Context, prior string, msgs []session.MessageWithParts) (string, error) {
	req := provider.Request{
		Model:    t.in.Model,
		System:   []string{summarySystem},
		Messages: toProviderMessages(prior, msgs),
		MaxOut:   summaryMaxOut,
		Options:  t.in.Option,
	}
	req.Messages = append(req.Messages, provider.Message{Role: provider.RoleUser, Text: summaryAsk})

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
