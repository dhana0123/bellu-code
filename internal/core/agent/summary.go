package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

const (
	// SummaryTimeout bounds one summary request.
	SummaryTimeout = 60 * time.Second
	// summaryMaxOut is the output budget of a summary.
	sessionSummaryMaxOut = 400
	// SummaryMaxInput is how much conversation text is sent, in bytes; a
	// longer conversation keeps its end.
	SummaryMaxInput = 48 * 1024
)

var (
	// ErrNothingToSummarize means the session has no messages with text.
	ErrNothingToSummarize = errors.New("summary: the session has no conversation yet")
	// ErrNoSummaryProvider means no model provider is wired.
	ErrNoSummaryProvider = errors.New("summary: no model provider is available")
)

// Summarize writes a short, pull-request style summary of what a session
// changed, with one request without tools to model ("provider/model"). It
// sends the visible user and assistant text, the tools that ran and the
// files the steps changed; nothing is stored.
func Summarize(ctx context.Context, store *session.Store, p provider.Provider, sessionID, model string) (string, error) {
	sess, err := store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	msgs, err := store.Messages(ctx, sessionID)
	if err != nil {
		return "", err
	}
	transcript := Transcript(session.Visible(msgs, sess.Revert))
	if strings.TrimSpace(transcript) == "" {
		return "", ErrNothingToSummarize
	}
	if p == nil {
		return "", ErrNoSummaryProvider
	}
	ctx, cancel := context.WithTimeout(ctx, SummaryTimeout)
	defer cancel()
	req := provider.Request{
		Model:    model,
		System:   []string{prompt("summary")},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "The conversation:\n\n" + transcript}},
		MaxOut:   sessionSummaryMaxOut,
	}
	var b strings.Builder
	for part, err := range p.Stream(ctx, req) {
		if err != nil {
			return "", err
		}
		switch part := part.(type) {
		case provider.TextDelta:
			b.WriteString(part.Text)
		case provider.Finish:
			if part.Reason == provider.FinishError || part.Reason == provider.FinishUnknown {
				return "", errors.New("summary: the model did not finish its answer")
			}
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", errors.New("summary: empty answer")
	}
	return out, nil
}

// Transcript renders messages as plain text for a summary: user and
// assistant text, the tools that ran, and the files each step changed.
// Synthetic messages are left out. A long transcript keeps its end, cut
// at a line start.
func Transcript(msgs []session.MessageWithParts) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.Message.Synthetic {
			continue
		}
		var text []string
		var tools []string
		for _, p := range m.Parts {
			switch p.Type {
			case session.PartText:
				var d struct{ Text string }
				if json.Unmarshal(p.Data, &d) == nil && strings.TrimSpace(d.Text) != "" {
					text = append(text, strings.TrimSpace(d.Text))
				}
			case session.PartTool:
				var d struct{ Tool, Status string }
				if json.Unmarshal(p.Data, &d) == nil && d.Tool != "" {
					tools = append(tools, d.Tool+" ("+d.Status+")")
				}
			}
		}
		who := "User"
		if m.Message.Role == session.RoleAssistant {
			who = "Assistant"
		}
		if len(text) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", who, strings.Join(text, "\n"))
		}
		if len(tools) > 0 {
			fmt.Fprintf(&b, "Tools: %s\n", strings.Join(tools, ", "))
		}
		if len(m.Message.ChangedFiles) > 0 {
			fmt.Fprintf(&b, "Changed files: %s\n", strings.Join(m.Message.ChangedFiles, ", "))
		}
	}
	s := b.String()
	if len(s) > SummaryMaxInput {
		s = s[len(s)-SummaryMaxInput:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = "(earlier messages left out)\n" + s
	}
	return s
}
