package session

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Notices of the session actions.
const (
	NothingToRedo = "Nothing to redo: the session has no reverted messages."
	NothingToUndo = "Nothing to undo: the session has no earlier message."
)

func toast(level store.ToastLevel, text string, env app.Env) store.Msg {
	return store.ToastShown{Level: level, Text: text, At: env.Now.UnixMilli()}
}

func eff(kind store.EffectKind, kv ...string) []store.Effect {
	return []store.Effect{store.NewEffect(kind, kv...)}
}

// Key implements app.View: typing and editing keys that are not shortcuts.
func (v *View) Key(env app.Env, k dialogs.Key) app.Outcome {
	id := routeID(env)
	if v.overlay {
		return app.Outcome{} // the overlay owns the keys until it closes
	}
	if s := v.sess(id); s.find.Open {
		return v.findKey(env, id, s, k)
	}
	if a := v.active(env.State, id); a.any() {
		out, _ := v.promptKey(env, id, a, k)
		return out
	}
	s := v.sess(id)
	switch {
	case k.Is("alt+up"):
		v.moveSelection(env, id, s, -1)
		return app.Outcome{}
	case k.Is("alt+down"):
		v.moveSelection(env, id, s, 1)
		return app.Outcome{}
	case k.Is("alt+enter"):
		return v.openMessageActions(env, id, s)
	case k.Is("alt+a"):
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: DialogSessionActions, Args: map[string]string{"session_id": id}}}}}
	case k.Is("alt+t"):
		if n := len(env.State.Toasts); n > 0 {
			return app.Outcome{Msgs: []any{store.ToastExpired{ID: env.State.Toasts[n-1].ID}}}
		}
		return app.Outcome{}
	case k.Is("alt+]"):
		return v.childNav(env, id, 1)
	case k.Is("alt+["):
		return v.childNav(env, id, -1)
	}
	in := v.input(env)
	if in == nil {
		return app.Outcome{}
	}
	if k.Chord.Key == "" && k.Text != "" { // paste
		return app.Outcome{Effects: v.ui.Paste(in, id, k.Text)}
	}
	switch {
	case k.Is("backspace"):
		in.DeleteBackward()
	case k.Is("delete"):
		in.DeleteForward()
	case k.Is("left"):
		in.Left(false)
	case k.Is("right"):
		in.Right(false)
	case k.Is("ctrl+a"):
		in.LineStart(false)
	case k.Is("ctrl+e"):
		in.LineEnd(false)
	case k.Is("ctrl+k"):
		in.KillToLineEnd()
	case k.Is("ctrl+w"):
		in.KillWordBackward()
	case k.Is("alt+b"):
		in.WordLeft(false)
	case k.Is("alt+f"):
		in.WordRight(false)
	case k.Is("ctrl+z"):
		in.Undo()
	case k.Is("alt+y"): // ctrl+y is redo (keys.ActComposerRedo)
		in.Yank()
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		in.Insert(k.Text)
	}
	return app.Outcome{Effects: v.ui.Sync(in, id)}
}

// Action implements app.View.
func (v *View) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	id := routeID(env)
	nav := map[keys.Action]string{keys.ActHistoryPrev: "up", keys.ActHistoryNext: "down", keys.ActSubmit: "enter", keys.ActInterrupt: "esc"}[a]
	if v.overlay && nav != "" {
		return v.overlayAction(env, nav)
	}
	if ap := v.active(env.State, id); ap.any() && nav != "" {
		if out, ok := v.promptAction(env, id, ap, nav); ok {
			return out, true
		}
	}
	s := v.sess(id)
	ss := env.State.Sessions[id]
	in := v.input(env)
	if s.find.Open {
		if out, ok := v.findAction(env, id, s, a); ok {
			return out, true
		}
		if composer.OpForAction(string(a)) != composer.OpNone {
			return app.Outcome{}, true // focus is in the Find_Bar
		}
	}
	if op := composer.OpForAction(string(a)); op != composer.OpNone {
		if in == nil {
			return app.Outcome{}, true
		}
		if op == composer.OpDeleteChar && in.Len() == 0 {
			return app.Outcome{}, false // ctrl+d on an empty Composer exits
		}
		op.Apply(in.Buffer)
		return app.Outcome{Effects: v.ui.Sync(in, id)}, true
	}
	if in != nil && v.ui.Open() {
		pn := map[keys.Action]string{keys.ActHistoryPrev: "up", keys.ActHistoryNext: "down", keys.ActSubmit: "enter",
			keys.ActInterrupt: "esc", keys.ActAgentNext: "shift+tab", keys.ActAgentPrev: "shift+tab",
			keys.ActAutocompleteComplete: "tab", keys.ActAutocompletePrev: "up", keys.ActAutocompleteNext: "down"}[a]
		if pn != "" {
			if ok, effs := v.ui.Nav(in, pn, id); ok {
				return app.Outcome{Effects: effs}, true
			}
		}
	}
	switch a {
	case keys.ActAutocompleteComplete, keys.ActAutocompletePrev, keys.ActAutocompleteNext:
		return app.Outcome{}, false // no suggestions shown: the root falls back (ctrl+p opens the palette)
	}
	if out, ok := v.ui.Action(in, id, id, a); ok {
		return out, true
	}
	if out, ok := v.timelineAction(env, id, s, a); ok {
		return out, true
	}
	switch a {
	case keys.ActSubmit:
		if out, ok := v.enterOnShell(env, id, s); ok {
			return out, true
		}
		return v.submit(env, id), true
	case keys.ActComposerQueue:
		return v.submitDelivery(env, id, "queue"), true
	case keys.ActNewline:
		if in != nil {
			in.InsertNewline()
			return app.Outcome{Effects: v.ui.Sync(in, id)}, true
		}
		return app.Outcome{}, true
	case keys.ActHistoryPrev, keys.ActHistoryNext:
		// `down` on an empty prompt opens the Composer top slot: the tabs
		// subagents, shell, jobs, terminals (Requirement 8.7).
		if a == keys.ActHistoryNext && in != nil && in.Len() == 0 && !panels.JobTabsOf(id).Open {
			if _, load := panels.ToggleJobTabs(id); load.Kind != "" {
				return app.Outcome{Effects: []store.Effect{load}}, true
			}
		}
		v.history(env, ss, a == keys.ActHistoryPrev)
		if in != nil {
			return app.Outcome{Effects: v.ui.Sync(in, id)}, true
		}
		return app.Outcome{}, true
	case keys.ActInterrupt:
		return v.interrupt(env, id, s), true
	case keys.ActPageUp, keys.ActPageDown, keys.ActHalfPageUp, keys.ActHalfPageDown, keys.ActFirstMessage, keys.ActLastMessage:
		v.scrollBy(s, a)
		return app.Outcome{}, true
	case keys.ActToggleThink:
		s.expand = timeline.ToggleThinking(s.expand, s.rows)
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, "Thinking: "+s.expand.Thinking.String(), env)}}, true
	case keys.ActFind:
		s.find = findState{Open: true}
		return app.Outcome{}, true
	case keys.ActNextUserMessage, keys.ActPrevUserMessage:
		v.jumpUser(s, a == keys.ActNextUserMessage)
		return app.Outcome{}, true
	case keys.ActLineUp, keys.ActLineDown:
		if s.layout != nil {
			act := timeline.LineUp
			if a == keys.ActLineDown {
				act = timeline.LineDown
			}
			s.scroll = timeline.Scroll(s.layout, s.scroll, max(s.viewport, 1), act)
		}
		return app.Outcome{}, true
	case keys.ActCopySessionID:
		return copyOutcome(env, id, "Copied session id"), true
	case keys.ActCopyTranscript:
		return copyOutcome(env, transcript(ss), "Copied transcript"), true
	case keys.ActCopyLastAssistant:
		if t := lastAssistantText(ss); t != "" {
			return copyOutcome(env, t, "Message copied to clipboard"), true
		}
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, "No assistant message to copy", env)}}, true
	case keys.ActSessionRename:
		return app.Outcome{Msgs: []any{open(DialogRename, "session_id", id, "title", titleOf(env.State, id))}}, true
	case keys.ActPermFullscreen:
		if ap := v.active(env.State, id); ap.perm != nil {
			v.permFull = !v.permFull
		}
		return app.Outcome{}, true
	case keys.ActToggleTools:
		s.expand = timeline.ToggleTools(s.expand, s.rows)
		return app.Outcome{}, true
	case keys.ActToggleStamps:
		s.expand = timeline.ToggleTimestamps(s.expand)
		return app.Outcome{}, true
	case keys.ActSidebar:
		v.toggleSidebar(env, id)
		return app.Outcome{}, true
	case keys.ActSessionNew, keys.ActUndo, keys.ActRedo, keys.ActCompact, keys.ActExport:
		return v.sessionAction(env, id, a), true
	}
	return app.Outcome{}, false
}

func (v *View) toggleSidebar(env app.Env, id string) {
	if isSubagent(env.State, id) { // a subagent session has no sidebar (Requirement 8.15)
		return
	}
	if v.area(env) >= SidebarMinCols {
		v.files.SetSidebarHidden(!v.files.SidebarHidden())
		v.overlay = false
		return
	}
	v.overlay = !v.overlay
	v.sbIdx = 0
	for i, x := range env.State.SessionList {
		if x.ID == id {
			v.sbIdx = i
		}
	}
}

var scrollActions = map[keys.Action]timeline.ScrollAction{
	keys.ActPageUp: timeline.PageUp, keys.ActPageDown: timeline.PageDown,
	keys.ActHalfPageUp: timeline.HalfPageUp, keys.ActHalfPageDown: timeline.HalfPageDown,
	keys.ActFirstMessage: timeline.First, keys.ActLastMessage: timeline.Last,
}

func (v *View) scrollBy(s *sessState, a keys.Action) {
	if s.layout == nil {
		return
	}
	s.scroll = timeline.Scroll(s.layout, s.scroll, max(s.viewport, 1), scrollActions[a])
}

// history steps through the prompt history of the project when the cursor
// cannot move further in the composer.
func (v *View) history(env app.Env, ss *store.SessionState, prev bool) {
	b := env.Composer
	if b == nil {
		return
	}
	if prev && b.Up(false) || !prev && b.Down(false) {
		return
	}
	h := v.historyFor(ss)
	var text string
	var ok bool
	if prev {
		text, ok = h.Previous(b.Text())
	} else {
		text, ok = h.Next(b.Text())
	}
	if ok {
		b.SetText(text)
	}
}

func (v *View) historyFor(ss *store.SessionState) *composer.History {
	key := ""
	if ss != nil {
		key = ss.Meta.ProjectID
	}
	h := v.hist[key]
	if h == nil {
		h = composer.NewHistory(v.files, key)
		v.hist[key] = h
	}
	return h
}

// submit sends the composer text through the Core. The text stays in the
// composer until the Core accepts it (Requirement 5.16). While the session is
// busy the prompt is queued by the Core (Requirement 5.14).
func (v *View) submit(env app.Env, id string) app.Outcome {
	return v.submitDelivery(env, id, "")
}

// submitDelivery is submit with the delivery the queue key names (Requirement
// 21.42); while a turn runs "" means `queue` (Requirement 5.14). Pending attachments left
// by a failed upload are uploaded first, then the prompt is sent.
func (v *View) submitDelivery(env app.Env, id, delivery string) app.Outcome {
	in := v.input(env)
	if in == nil {
		return app.Outcome{}
	}
	if act, ok := v.ui.Alias(in.Buffer.Text()); ok { // a Slash_Alias runs its palette action
		in.SetText("")
		return app.Outcome{Msgs: []any{app.RunAction{Action: act}}}
	}
	if pend := in.PendingAttachments(); len(pend) > 0 {
		return app.Outcome{Effects: []store.Effect{composerui.UploadPendingEffect(id, pend, true)}}
	}
	text := in.Expand()
	var files []wire.FileRef
	var agents []string
	hasAttachment := false
	for _, c := range in.Chips() {
		switch c.Kind {
		case composer.ChipAttachment:
			hasAttachment = true
			files = append(files, wire.FileRef{Kind: "upload", UploadID: c.Ref, Name: c.Label})
		case composer.ChipMention:
			if c.TargetKind == "agent" {
				agents = append(agents, c.Label)
			} else {
				files = append(files, wire.FileRef{Kind: "path", Path: c.Label, Name: c.Label})
			}
		}
	}
	if strings.TrimSpace(text) == "" && !hasAttachment {
		return app.Outcome{}
	}
	st := env.State
	agent := st.ActiveAgent
	prov, model := st.Selection.Model.ProviderID, st.Selection.Model.ModelID
	if ss := st.Sessions[id]; ss != nil {
		if ss.Meta.Agent != "" && agent == "" {
			agent = ss.Meta.Agent
		}
		if ss.Meta.Model != nil && model == "" {
			prov, model = ss.Meta.Model.ProviderID, ss.Meta.Model.ModelID
		}
	}
	kv := []string{"session_id", id, "text", text,
		"agent", agent, "provider", prov, "model", model, "effort", st.Selection.Effort}
	if len(files) > 0 {
		b, _ := json.Marshal(files)
		kv = append(kv, "files", string(b))
	}
	if len(agents) > 0 {
		b, _ := json.Marshal(agents)
		kv = append(kv, "agents", string(b))
	}
	if st.Busy(id) { // the queue key while idle is a normal prompt (Requirement 21.43)
		if delivery == "" {
			delivery = "queue"
		}
		kv = append(kv, "delivery", delivery)
	}
	return app.Outcome{Effects: eff(app.EffSessionSubmit, kv...)}
}

// interrupt applies the double-press rule (Requirements 9.16, 9.17): the first
// press calls the Core and shows a pending indicator; a second press within 2 s
// confirms the stop without a dialog.
func (v *View) interrupt(env app.Env, id string, s *sessState) app.Outcome {
	ns, act := store.InterruptPress(s.interrupt, env.State.Busy(id), env.Now.UnixMilli())
	s.interrupt = ns
	switch act {
	case store.InterruptRequest:
		s.intPending = true
		return app.Outcome{Effects: eff(app.EffSessionInterrupt, "session_id", id, "confirm", "0")}
	case store.InterruptConfirm:
		s.intPending = true
		return app.Outcome{Effects: eff(app.EffSessionInterrupt, "session_id", id, "confirm", "1")}
	}
	s.intPending = false
	return app.Outcome{}
}

// userMessages returns the ordered user messages of a session.
func userMessages(ss *store.SessionState) []*store.MessageState {
	var out []*store.MessageState
	for _, m := range ss.OrderedMessages() {
		if m.Meta.Role == "user" {
			out = append(out, m)
		}
	}
	return out
}

// undoTarget is the message undo reverts to: the newest user message, or the
// user message before the revert point when the session is already reverted.
func undoTarget(ss *store.SessionState) *store.MessageState {
	users := userMessages(ss)
	if ss.Reverted == nil {
		if len(users) == 0 {
			return nil
		}
		return users[len(users)-1]
	}
	var prev *store.MessageState
	for _, m := range users {
		if m.Meta.ID == ss.Reverted.MessageID {
			return prev
		}
		prev = m
	}
	return prev
}

func messageText(m *store.MessageState) string {
	var sb strings.Builder
	for _, p := range m.Parts {
		if p.Part.Type == "text" {
			sb.WriteString(p.Part.Text())
		}
	}
	return sb.String()
}

// sessionAction runs the session-level actions: new, undo, redo, compact, export.
func (v *View) sessionAction(env app.Env, id string, a keys.Action) app.Outcome {
	ss := env.State.Sessions[id]
	s := v.sess(id)
	switch a {
	case keys.ActSessionNew:
		return app.Outcome{Effects: eff(app.EffSessionNew)}
	case keys.ActUndo:
		if ss == nil {
			return app.Outcome{}
		}
		t := undoTarget(ss)
		if t == nil {
			return app.Outcome{Msgs: []any{toast(store.ToastInfo, NothingToUndo, env)}}
		}
		return v.revert(env, id, s, t)
	case keys.ActRedo:
		if ss == nil || ss.Reverted == nil {
			return app.Outcome{Msgs: []any{toast(store.ToastInfo, NothingToRedo, env)}}
		}
		return app.Outcome{Effects: eff(app.EffSessionUnrevert, "session_id", id)}
	case keys.ActCompact:
		s.compacting = true
		s.extra = withoutRows(s.extra, rowCompact, rowCompDone)
		s.extra = append(s.extra, timeline.Row{Kind: timeline.RowStatus, ID: rowCompact, Text: "⠋ Compacting session…"})
		return app.Outcome{Effects: eff(app.EffSessionCompact, "session_id", id)}
	case keys.ActExport:
		return app.Outcome{Effects: eff(app.EffSessionExport, "session_id", id)}
	}
	return app.Outcome{}
}

func withoutRows(rows []timeline.Row, ids ...string) []timeline.Row {
	out := rows[:0:0]
	for _, r := range rows {
		drop := false
		for _, id := range ids {
			if r.ID == id {
				drop = true
			}
		}
		if !drop {
			out = append(out, r)
		}
	}
	return out
}

// revert reverts to message m and remembers its text for the composer.
func (v *View) revert(env app.Env, id string, s *sessState, m *store.MessageState) app.Outcome {
	s.restore = messageText(m)
	return app.Outcome{Effects: eff(app.EffSessionRevert, "session_id", id, "message_id", m.Meta.ID)}
}

func (v *View) moveSelection(env app.Env, id string, s *sessState, d int) {
	ss := env.State.Sessions[id]
	if ss == nil {
		return
	}
	n := len(ss.OrderedMessages())
	if n == 0 {
		return
	}
	switch {
	case s.selected < 0 && d < 0:
		s.selected = n - 1
	case s.selected < 0:
		s.selected = 0
	default:
		s.selected = max(0, min(n-1, s.selected+d))
	}
}

func (v *View) openMessageActions(env app.Env, id string, s *sessState) app.Outcome {
	ss := env.State.Sessions[id]
	if ss == nil || s.selected < 0 {
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, "Select a message first (alt+up, alt+down).", env)}}
	}
	ms := ss.OrderedMessages()
	if s.selected >= len(ms) {
		return app.Outcome{}
	}
	return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: DialogMessageActions,
		Args: map[string]string{"session_id": id, "message_id": ms[s.selected].Meta.ID}}}}}
}

// childNav opens the next or previous session of the Core session tree.
func (v *View) childNav(env app.Env, id string, dir int) app.Outcome {
	next := store.ChildNav(store.SessionNodes(env.State), id, dir)
	if next == id {
		return app.Outcome{}
	}
	return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: next}}}}
}

// Message implements app.MessageView: results of the session effects.
func (v *View) Message(env app.Env, msg any) app.Outcome {
	switch m := msg.(type) {
	case app.LoadingElapsed:
		v.sess(m.SessionID).slowLoad = true
	case app.SessionOpResult:
		return v.result(env, m)
	case app.RouteChange:
		return v.routeChange(env, m)
	case app.JumpToMessage:
		if m.SessionID == routeID(env) {
			s := v.sess(m.SessionID)
			if !v.scrollToMessage(s, m.MessageID) {
				s.jumpTo = m.MessageID // the rows are not laid out yet
			}
		}
	case app.GoToTarget:
		s := v.sess(m.SessionID)
		s.jumpAnchor, s.jumpAction = m.Anchor, m.Action
	case app.DraftEdited:
		v.draftEdited(env)
	case app.DraftTick:
		v.clk.t = env.Now
		for _, d := range v.drafts {
			d.Tick()
		}
	case app.DraftFlush:
		v.draftEdited(env)
		for _, d := range v.drafts {
			d.Flush()
		}
	default:
		if composerui.Handles(msg) {
			if in := v.input(env); in != nil {
				return app.Outcome{Msgs: v.ui.Message(msg, in, routeID(env), env.Now.UnixMilli())}
			}
		}
	}
	return app.Outcome{}
}

func (v *View) draftsFor(id string) *composer.Drafts {
	d := v.drafts[id]
	if d == nil {
		d = composer.NewDrafts(v.files, &v.clk, id)
		v.drafts[id] = d
	}
	return d
}

// draftEdited notes the composer text as the unsent draft of the open session.
func (v *View) draftEdited(env app.Env) {
	in := v.input(env)
	if in == nil || env.State.Route.Kind != store.RouteSession {
		return
	}
	v.clk.t = env.Now
	v.draftsFor(env.State.Route.SessionID).Edit(in.Expand())
}

// routeChange saves the draft of the session being left and restores the draft
// of the session being entered (Requirement 5.13).
func (v *View) routeChange(env app.Env, m app.RouteChange) app.Outcome {
	out := v.routeDrafts(env, m)
	if m.To.Kind == store.RouteSession {
		// The MCP section of the sidebar reads the servers (Requirement 21.159).
		out.Effects = append(out.Effects, store.NewEffect(app.EffSidebarMCP))
	}
	return out
}

func (v *View) routeDrafts(env app.Env, m app.RouteChange) app.Outcome {
	in := v.input(env)
	if in == nil {
		return app.Outcome{}
	}
	v.clk.t = env.Now
	if m.From.Kind == store.RouteSession {
		d := v.draftsFor(m.From.SessionID)
		d.Edit(in.Expand())
		d.Flush()
		in.SetText("")
	}
	if m.To.Kind == store.RouteSession {
		v.ui = composerui.New(composerui.OwnerSession)
		if in.Buffer.Text() == "" {
			if t := v.draftsFor(m.To.SessionID).Restore(); t != "" {
				in.SetText(t)
			}
		}
	}
	return app.Outcome{}
}

func (v *View) result(env app.Env, r app.SessionOpResult) app.Outcome {
	s := v.sess(r.SessionID)
	switch r.Op {
	case app.OpRevert:
		if r.Err == "" && env.Composer != nil && s.restore != "" {
			env.Composer.SetText(s.restore)
		}
		s.restore = ""
	case app.OpCompact:
		s.compacting = false
		s.extra = withoutRows(s.extra, rowCompact, rowCompDone)
		if r.Err != "" {
			s.extra = append(s.extra, timeline.Row{Kind: timeline.RowError, ID: rowCompDone, Text: "Compaction failed: " + r.Err})
		} else {
			s.extra = append(s.extra, timeline.Row{Kind: timeline.RowStatus, ID: rowCompDone, Text: "✓ Session compacted"})
		}
	case app.OpSubmit:
		if in := v.input(env); r.Err == "" && in != nil && in.Expand() == r.Text {
			in.SetText("")
			if r.Text != "" {
				v.historyFor(env.State.Sessions[r.SessionID]).Add(r.Text)
			}
			v.draftsFor(r.SessionID).Clear()
		}
	case app.OpRename:
		if r.Err != "" { // keep the rename input open with the typed text (Requirement 9.6)
			return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: DialogRename,
				Args: map[string]string{"session_id": r.SessionID, "title": s.rename}}}}}
		}
	case app.OpDelete:
		if r.Err == "" {
			delete(v.per, r.SessionID)
		}
	}
	return app.Outcome{}
}

// Mouse implements app.MouseView: the wheel scrolls the timeline.
func (v *View) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
	if m.Wheel == 0 && !m.Release {
		// The ✕ of the sidebar heading closes the sidebar; the ☰ of the title
		// row opens it.
		if v.sidebarShown && m.Y == 0 && v.sbScroll == 0 && m.X >= v.mainX-5 && m.X <= v.mainX-3 {
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActSidebar}}}
		}
		if v.sidebarShown {
			if out, ok := v.navClick(m.X, m.Y); ok {
				return out
			}
		}
		if v.menuY >= 0 && m.Y == v.menuY && m.X >= v.menuX-1 && m.X <= v.menuX {
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActSidebar}}}
		}
		// A click on the Composer chips opens the agent or the model dialog.
		if m.Y == v.chipY && v.chipY >= 0 {
			x := m.X - v.chipX
			for _, c := range v.chips {
				if x >= c.X0 && x < c.X1 {
					switch c.Kind {
					case "agent":
						return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActAgentList}}}
					case "model":
						return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActModelList}}}
					case "attach":
						return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActPalette}}}
					}
				}
			}
		}
	}
	if m.Wheel == 0 {
		// A click on a row of the Projects section expands a project, opens a
		// session or creates one (Requirements 21.149, 21.150); a click on an MCP
		// row opens the MCP dialog (Requirement 21.160).
		if out, ok := sidebarProjectsClick(env, m.X, m.Y); ok {
			return out
		}
		if out, ok := sidebarMCPClick(m.X, m.Y); ok {
			return out
		}
		if v.jumpClick(env, m) {
			return app.Outcome{}
		}
		return v.timelineClick(env, m)
	}
	rows := max(env.State.Prefs.ScrollSpeed, 1) * m.Wheel
	if m.Rows > 0 {
		rows = m.Rows * m.Wheel
	}
	if v.sidebarWheel(m.X, rows) { // a sidebar taller than its area scrolls
		return app.Outcome{}
	}
	s := v.sess(routeID(env))
	if s.layout == nil {
		return app.Outcome{}
	}
	// rows is tui.scroll_speed, or the count of tui.scroll_acceleration (Requirement 21.94).
	off := s.layout.Offset(s.scroll, max(s.viewport, 1)) + rows
	s.scroll = s.layout.StateAt(max(off, 0), max(s.viewport, 1), s.scroll)
	return app.Outcome{}
}

// jumpUser scrolls the next or previous user message, counted from the first
// visible row, to the top of the Timeline. It does nothing when there is none.
func (v *View) jumpUser(s *sessState, next bool) {
	if s.layout == nil {
		return
	}
	vp := max(s.viewport, 1)
	first, ok := s.layout.RowAt(s.layout.Offset(s.scroll, vp))
	if !ok {
		return
	}
	anchors := timeline.UserAnchors(s.rows)
	var a timeline.Anchor
	if next {
		a, ok = timeline.NextUser(anchors, first)
	} else {
		a, ok = timeline.PrevUser(anchors, first)
	}
	if !ok {
		return
	}
	if top, found := s.layout.Top(a.ID); found {
		s.scroll = s.layout.StateAt(top, vp, s.scroll)
	}
}

// copyOutcome copies text and reports the result as a toast.
func copyOutcome(env app.Env, text, done string) app.Outcome {
	if err := Copy(text); err != nil {
		return app.Outcome{Msgs: []any{toast(store.ToastError, store.ErrorToastText("Could not copy: "+err.Error()), env)}}
	}
	return app.Outcome{Msgs: []any{toast(store.ToastSuccess, done, env)}}
}

// transcript is the plain text of the user and assistant messages in order,
// each preceded by a line naming its role.
func transcript(ss *store.SessionState) string {
	if ss == nil {
		return ""
	}
	var parts []string
	for _, m := range ss.OrderedMessages() {
		if m.Meta.Role != "user" && m.Meta.Role != "assistant" {
			continue
		}
		if t := messageText(m); strings.TrimSpace(t) != "" {
			parts = append(parts, m.Meta.Role+":\n"+t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// scrollToMessage scrolls the Timeline so the first row of the message is at
// the top. It reports false when the layout has no row of the message.
func (v *View) scrollToMessage(s *sessState, messageID string) bool {
	if s.layout == nil {
		return false
	}
	for _, r := range s.rows {
		if r.MessageID != messageID {
			continue
		}
		if top, ok := s.layout.Top(r.ID); ok {
			s.scroll = s.layout.StateAt(top, max(s.viewport, 1), s.scroll)
			s.jumpTo = ""
			return true
		}
	}
	return false
}

// lastAssistantText is the text of the newest assistant message that has any.
func lastAssistantText(ss *store.SessionState) string {
	if ss == nil {
		return ""
	}
	msgs := ss.OrderedMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Meta.Role != "assistant" {
			continue
		}
		if t := messageText(msgs[i]); strings.TrimSpace(t) != "" {
			return t
		}
	}
	return ""
}

// jumpClick scrolls the Timeline to the end when the click lands on the
// jump-to-bottom control under it (Requirement 8.6).
func (v *View) jumpClick(env app.Env, m dialogs.Mouse) bool {
	s := v.sess(routeID(env))
	if s.jumpY < 0 || m.Y != s.jumpY+s.tlY {
		return false
	}
	x := m.X - v.mainX
	if x < s.jumpX0 || x >= s.jumpX1 {
		return false
	}
	s.scroll = store.ScrollState{Pinned: true}
	return true
}
