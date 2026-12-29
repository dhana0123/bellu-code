package timeline

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// RowKind names the kind of a timeline row.
type RowKind string

// Row kinds.
const (
	RowUser          RowKind = "user"
	RowAssistantText RowKind = "assistant_text"
	RowReasoning     RowKind = "reasoning"
	RowTool          RowKind = "tool"
	RowToolGroup     RowKind = "tool_group"
	RowDiff          RowKind = "diff"
	RowError         RowKind = "error"
	RowStatus        RowKind = "status"
	RowEmpty         RowKind = "empty"
	RowGeneric       RowKind = "generic"
	// RowActivity wraps a run of tools, thoughts and notices at low verbosity.
	RowActivity RowKind = "activity"
)

// EmptyRowID is the ID of the empty-session row.
const EmptyRowID = "empty"

// Grouping selects whether adjacent exploration tools merge into one row.
type Grouping string

// Grouping values, as in the web timeline settings.
const (
	GroupAuto Grouping = "auto"
	GroupNone Grouping = "none"
)

// ExplorationTools are the tools that merge into a tool_group, as in the web
// row builder.
var ExplorationTools = map[string]bool{
	"read": true, "glob": true, "grep": true, "webfetch": true,
	"websearch": true, "list": true, "seek": true,
}

// RowOpts configures BuildRows. The zero value means no grouping.
type RowOpts struct {
	Grouping Grouping
	// OpenCallIDs are call ids of tool parts with an open permission or
	// question request. Such parts stay pinned (visible) inside a group.
	OpenCallIDs map[string]bool
	// OwnRowIDs are part ids that stay rows of their own, never grouped.
	OwnRowIDs map[string]bool
	// Verbosity is "low" to fold runs of tools, thoughts and notices into
	// activity rows, as the web row builder does. Any other value keeps them flat.
	Verbosity string
	// Thinking is the Thinking_Mode. ThinkHidden leaves reasoning parts out of
	// the rows, so scroll offsets count only what shows.
	Thinking store.ThinkingMode
	// SessionID and State are passed on to the post-row passes (RowCtx). The
	// base rows do not depend on them.
	SessionID string
	State     *store.State
}

// VerbosityLow folds runs into activity rows.
const VerbosityLow = "low"

// Row is one timeline row. ID is stable: message id plus part id (or message id
// alone for rows made from a message). Version changes whenever the source
// message or part changes.
type Row struct {
	Kind      RowKind
	ID        string
	Version   int
	MessageID string
	PartID    string
	// Parts holds the source parts: one for a leaf row, the run for a tool_group.
	Parts []wire.Part
	// Pinned are the parts of a tool_group that must stay visible (failed,
	// awaiting permission, open request).
	Pinned []wire.Part
	// Text is the text of user, assistant_text, reasoning, status and error rows.
	Text string
	// TypeName is the part type shown by a generic row.
	TypeName string
	// Tool is the tool name of a tool row.
	Tool string
	// Status is the tool status of a tool row.
	Status string
	// Children are the rows folded into an activity row.
	Children []Row
	// Ext carries the data of a row that a post-row pass adds, for the renderer
	// of its kind. BuildRows leaves it nil. Version must change with it.
	Ext any
	// Gap asks for a blank line above the row: it starts a new block (a reply
	// after tool calls, tool calls after a reply). See MarkGaps.
	Gap bool
}

// gapVersion is added to the Version of a row with Gap, so the cached render
// without the blank line is not reused.
const gapVersion = 1 << 30

// MarkGaps sets Gap on every row that starts a new block of a turn: assistant
// text after tools or thoughts, tools or thoughts after text, and one reply
// paragraph after another. User rows and turn footers carry their own blank
// line below, so the row after them gets none, and a user row gets none above
// it, so a jump to it puts the message itself at the top.
func MarkGaps(rows []Row) []Row {
	block := func(k RowKind) string {
		switch k {
		case RowUser:
			return "user"
		case RowAssistantText:
			return "text"
		case RowTurnFooter:
			return "footer"
		case RowEmpty:
			return "empty"
		}
		return "activity"
	}
	for i := 1; i < len(rows); i++ {
		prev, cur := block(rows[i-1].Kind), block(rows[i].Kind)
		gap := prev != "user" && prev != "footer" && prev != "empty" && cur != "footer" && cur != "user" &&
			(prev != cur || cur == "text")
		if gap && !rows[i].Gap {
			rows[i].Gap = true
			rows[i].Version += gapVersion
		}
	}
	return rows
}

// BuildRows turns messages (in order) into timeline rows. It is pure: the same
// input gives the same rows. A session without messages gives one empty row.
func BuildRows(messages []*store.MessageState, opts RowOpts) []Row {
	if len(messages) == 0 {
		return []Row{{Kind: RowEmpty, ID: EmptyRowID, Text: "This session has no messages yet."}}
	}
	var rows []Row
	group := -1 // index in rows of the open tool_group
	groupTurn := ""
	closeGroup := func() { group = -1 }
	for _, m := range messages {
		if m == nil {
			continue
		}
		meta := m.Meta
		if meta.Role == "user" || (group >= 0 && (meta.TurnID == "" || meta.TurnID != groupTurn)) {
			closeGroup()
		}
		for _, ps := range m.Parts {
			p := ps.Part
			if p.MessageID == "" {
				p.MessageID = meta.ID
			}
			if p.Type == "finish" && FinishNote(finishReason(p)) == "" {
				continue // a normal end is hidden; the turn footer marks it
			}
			if p.Type == wire.PartReasoning && opts.Thinking == store.ThinkHidden {
				continue // hidden thinking leaves no row and does not end a group
			}
			if tool, ok := p.Tool(); ok && opts.Grouping == GroupAuto && !opts.OwnRowIDs[p.ID] &&
				ExplorationTools[strings.ToLower(tool.Tool)] {
				if group < 0 {
					rows = append(rows, Row{Kind: RowToolGroup, ID: rowID(meta.ID, p.ID), MessageID: meta.ID, PartID: p.ID})
					group = len(rows) - 1
					groupTurn = meta.TurnID
				}
				g := &rows[group]
				g.Parts = append(g.Parts, p)
				g.Version += ps.Version + 1
				if pinned(p, tool, opts) {
					g.Pinned = append(g.Pinned, p)
				}
				continue
			}
			closeGroup()
			rows = append(rows, partRow(meta, ps))
		}
		if len(meta.Error) > 0 && string(meta.Error) != "null" {
			closeGroup()
			rows = append(rows, Row{
				Kind: RowError, ID: rowID(meta.ID, "error"), Version: m.Version, MessageID: meta.ID,
				Text: errorText(meta.Error),
			})
		}
	}
	if opts.Verbosity == VerbosityLow {
		rows = foldActivity(rows, messages, opts)
	}
	return applyPostRows(rows, RowCtx{SessionID: opts.SessionID, Messages: messages, Opts: opts, State: opts.State})
}

// foldable reports whether a row joins an activity run at low verbosity:
// tools (except questions), thoughts and notices that are not own-row parts.
func foldable(r Row, opts RowOpts) bool {
	if len(r.Parts) == 0 || opts.OwnRowIDs[r.PartID] {
		return false
	}
	switch r.Kind {
	case RowReasoning:
		return true
	case RowTool:
		return !strings.EqualFold(r.Tool, "question")
	case RowToolGroup:
		return true
	case RowStatus, RowError:
		return r.Parts[0].Type == "notice"
	}
	return false
}

// foldActivity wraps adjacent foldable rows of one turn into activity rows.
func foldActivity(rows []Row, messages []*store.MessageState, opts RowOpts) []Row {
	turn := map[string]string{}
	for _, m := range messages {
		if m != nil {
			turn[m.Meta.ID] = m.Meta.TurnID
		}
	}
	var out []Row
	open := false
	for _, r := range rows {
		if !foldable(r, opts) {
			open = false
			out = append(out, r)
			continue
		}
		if open {
			last := &out[len(out)-1]
			if last.MessageID == r.MessageID || (turn[r.MessageID] != "" && turn[r.MessageID] == turn[last.MessageID]) {
				last.Children = append(last.Children, r)
				last.Parts = append(last.Parts, r.Parts...)
				last.Pinned = append(last.Pinned, rowPinned(r, opts)...)
				last.Version += r.Version
				continue
			}
		}
		out = append(out, Row{
			Kind: RowActivity, ID: r.ID, Version: r.Version, MessageID: r.MessageID, PartID: r.PartID,
			Children: []Row{r}, Parts: append([]wire.Part(nil), r.Parts...), Pinned: rowPinned(r, opts),
		})
		open = true
	}
	return out
}

// rowPinned lists the parts of a foldable row that must stay visible.
func rowPinned(r Row, opts RowOpts) []wire.Part {
	switch r.Kind {
	case RowToolGroup:
		return r.Pinned
	case RowTool:
		if t, ok := r.Parts[0].Tool(); ok && pinned(r.Parts[0], t, opts) {
			return r.Parts
		}
	case RowError:
		return r.Parts
	}
	return nil
}

func rowID(messageID, partID string) string { return messageID + "/" + partID }

// FinishNote is the row text of a finish part, "" for a normal end (stop,
// tool calls, unknown), which shows no row.
func FinishNote(reason string) string {
	if reason == "length" {
		return "Stopped: the reply reached the output limit"
	}
	return ""
}

func finishReason(p wire.Part) string {
	var d struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(p.Data, &d)
	return d.Reason
}

func pinned(p wire.Part, t wire.ToolPart, opts RowOpts) bool {
	if t.Status == "error" || t.Status == "awaiting_permission" {
		return true
	}
	return p.CallID != "" && opts.OpenCallIDs[p.CallID]
}

func errorText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Message != "" {
		return o.Message
	}
	return string(raw)
}

// partRow builds the row of one non-grouped part.
func partRow(meta wire.Message, ps store.PartState) Row {
	p := ps.Part
	r := Row{ID: rowID(meta.ID, p.ID), Version: ps.Version, MessageID: meta.ID, PartID: p.ID, Parts: []wire.Part{p}}
	switch p.Type {
	case wire.PartText:
		r.Text = p.Text()
		if meta.Role == "user" {
			r.Kind = RowUser
		} else {
			r.Kind = RowAssistantText
		}
	case wire.PartReasoning:
		r.Kind, r.Text = RowReasoning, p.Text()
	case wire.PartTool:
		r.Kind = RowTool
		if t, ok := p.Tool(); ok {
			r.Tool, r.Status = t.Tool, t.Status
		}
	case "diff", "patch":
		r.Kind = RowDiff
	case "attachment", "file":
		r.Kind, r.TypeName = RowAttachment, p.Type
	case "notice":
		r.Kind, r.Text = RowStatus, p.Text()
		var d struct {
			Level string `json:"level"`
		}
		if json.Unmarshal(p.Data, &d) == nil && d.Level == "error" {
			r.Kind = RowError
		}
	case "finish":
		r.Kind, r.Text, r.TypeName = RowStatus, FinishNote(finishReason(p)), p.Type
	case "compaction":
		r.Kind, r.Text = RowStatus, p.Text()
		r.TypeName = p.Type
	default:
		r.Kind, r.TypeName = RowGeneric, p.Type
	}
	return r
}
