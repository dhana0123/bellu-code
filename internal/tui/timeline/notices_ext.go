package timeline

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// RowNotice is the kind of the rows that replace the rows of a message that
// carries a `notice` (Requirements 22.26 and 22.27).
const RowNotice RowKind = "notice"

// Notice sources and states of the Core `notice` object.
const (
	NoticeSubagent = "subagent"
	NoticeShell    = "shell"
	NoticeCodeMode = "codemode"
	NoticeGoal     = "goal"

	NoticeCompleted = "completed"
	NoticeError     = "error"
	NoticeCancelled = "cancelled"
)

// NoticeInfo is the Ext of a notice row.
type NoticeInfo struct {
	Source string
	State  string
	// Actor is the name in the completion rows: Subagent (or the agent name),
	// Shell or Script. Empty for the plain notice rows.
	Actor string
	// Text is the description of the notice: the text of the message parts.
	Text string
	// SessionID is notice.session_id, the child session of a subagent.
	SessionID string
	// Created is time_created of the message in milliseconds, for the fade-in.
	Created int64
}

// noticeActor names who finished, from the source (Requirement 22.26).
func noticeActor(source, agent string) string {
	switch source {
	case NoticeSubagent:
		if strings.TrimSpace(agent) != "" {
			return titleCase(agent)
		}
		return "Subagent"
	case NoticeShell:
		return "Shell"
	case NoticeCodeMode:
		return "Script"
	}
	return ""
}

// noticeVerb returns the verb, the token and the marker of a completion row,
// and false when the state is not one of the three the Core sends.
func noticeVerb(state string) (verb string, tok theme.Token, marker string, ok bool) {
	switch state {
	case "", NoticeCompleted:
		return "finished", "info", "↳", true
	case NoticeError:
		return "failed", "error", "!", true
	case NoticeCancelled, "canceled":
		return "cancelled", "warning", "!", true
	}
	return "", "", "", false
}

// completionSource reports the sources that draw a completion row.
func completionSource(source string) bool {
	return source == NoticeSubagent || source == NoticeShell || source == NoticeCodeMode
}

// messageText joins the text of the parts of a message into one line.
func messageText(m *store.MessageState) string {
	var parts []string
	for _, p := range m.Parts {
		if t := strings.Join(strings.Fields(p.Part.Text()), " "); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// RenderNotice draws a notice row at width. fade is the fade-in fraction of the
// weak text (see TurnFooter).
func RenderNotice(in NoticeInfo, width int, prof theme.Profile, fade float64) []string {
	if width < 1 {
		return nil
	}
	pt := painter{p: prof}
	weak := weakPaint(prof, fade)
	if completionSource(in.Source) {
		if verb, tok, marker, ok := noticeVerb(in.State); ok {
			head := marker + " " + in.Actor + " " + verb
			if render.Width(head) >= width {
				return []string{pt.paint(style{tok: tok}, render.Truncate(head, width))}
			}
			line := pt.paint(style{tok: tok}, head)
			if in.Text != "" {
				if rest := width - render.Width(head); rest > 0 {
					line += weak(render.Truncate(" · "+in.Text, rest))
				}
			}
			return []string{line}
		}
	}
	marker := "◈"
	if in.Source == NoticeGoal {
		marker = "◎"
	}
	text := in.Text
	if text == "" {
		text = in.Source
	}
	var out []string
	for _, l := range render.Wrap(marker+" "+text, width) {
		out = append(out, weak(l))
	}
	return out
}

// NoticeTarget returns the child session that a click on row opens: the
// `notice.session_id` of a subagent notice row (Requirement 22.27).
func NoticeTarget(row Row) (sessionID string, ok bool) {
	if row.Kind != RowNotice {
		return "", false
	}
	in, isInfo := row.Ext.(NoticeInfo)
	if !isInfo || in.Source != NoticeSubagent || in.SessionID == "" {
		return "", false
	}
	return in.SessionID, true
}

func init() {
	RegisterPostRowsPriority(10, noticePass)
	RegisterRowRenderer(RowNotice, func(row Row, ctx RowRenderCtx) []string {
		in, ok := row.Ext.(NoticeInfo)
		if !ok {
			return nil
		}
		return RenderNotice(in, ctx.Width, ctx.Profile, fadeFraction(in.Created))
	})
}

// noticePass replaces the rows of each message that carries a notice with one
// notice row. A message without rows gets its row after the rows of the
// messages before it. Folded activity rows are left alone.
func noticePass(rows []Row, ctx RowCtx) []Row {
	var notices []*store.MessageState
	for _, m := range ctx.Messages {
		if m != nil && m.Meta.Notice != nil {
			notices = append(notices, m)
		}
	}
	if len(notices) == 0 {
		return rows
	}
	byMsg := map[string]*store.MessageState{}
	for _, m := range notices {
		byMsg[m.Meta.ID] = m
	}
	mk := func(m *store.MessageState) Row {
		n := m.Meta.Notice
		in := NoticeInfo{
			Source: n.Source, State: n.State, Text: messageText(m), SessionID: n.SessionID,
			Created: m.Meta.TimeCreated, Actor: noticeActor(n.Source, m.Meta.Agent),
		}
		return Row{Kind: RowNotice, ID: m.Meta.ID + "/notice", MessageID: m.Meta.ID, Version: hashOf(in), Ext: in}
	}
	done := map[string]bool{}
	out := make([]Row, 0, len(rows)+len(notices))
	for _, r := range rows {
		m := byMsg[r.MessageID]
		switch {
		case m == nil || r.Kind == RowActivity || r.Kind == RowEmpty:
			out = append(out, r)
		case !done[m.Meta.ID]:
			done[m.Meta.ID] = true
			out = append(out, mk(m))
		}
	}
	// Notices that had no row: place them after the rows of earlier messages.
	for _, m := range notices {
		if done[m.Meta.ID] || hasMessageRow(out, m.Meta.ID) {
			continue
		}
		before := map[string]bool{}
		for _, o := range ctx.Messages {
			if o == nil {
				continue
			}
			if o == m {
				break
			}
			before[o.Meta.ID] = true
		}
		at := 0
		for i, r := range out {
			if before[r.MessageID] {
				at = i + 1
			}
		}
		out = append(out, Row{})
		copy(out[at+1:], out[at:])
		out[at] = mk(m)
	}
	return out
}

func hasMessageRow(rows []Row, id string) bool {
	for _, r := range rows {
		if r.MessageID == id {
			return true
		}
	}
	return false
}
