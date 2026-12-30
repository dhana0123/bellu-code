package store

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Reload and toast policy.
const (
	MaxLoadRetries   = 3
	LoadRetryDelayMS = 2000
	ToastTTLMS       = 5000
	MaxErrorToastLen = 200
)

// Reduce applies one Msg to the state. It is pure: the input State and the
// values it references are never modified; touched maps and slices are copied.
// Unknown messages return the state unchanged.
func Reduce(s State, m Msg) (State, []Effect) {
	s, effs := reduceBase(s, m)
	return reduceExt(s, m, effs)
}

// reduceBase is the built-in reducer; Reduce runs the registered extension
// reducers after it.
func reduceBase(s State, m Msg) (State, []Effect) {
	switch m := m.(type) {
	case ConnChanged:
		s.Conn = m.State
		return s, nil
	case ServerConnected:
		s.Conn = ConnConnected
		return s, []Effect{NewEffect(EffLoadPermissions), NewEffect(EffLoadQuestions)}
	case ServerHeartbeat:
		s.Setup.LastHeartbeat = m.At
		return s, nil
	case ServerResync:
		return reduceResync(s)
	case SessionCreated:
		return upsertSessionInfo(s, m.Data.Session), nil
	case SessionUpdated:
		return upsertSessionInfo(s, m.Data.Session), nil
	case SessionDeleted:
		return reduceSessionDeleted(s, m.Data.SessionID), nil
	case SessionIdle:
		return reduceSessionIdle(s, m.Data)
	case SessionError:
		return reduceSessionError(s, m)
	case SessionRetry:
		if ss, n := editSession(&s, m.Data.SessionID, false); ss != nil {
			d := m.Data
			n.Retry = &d
		}
		return s, nil
	case MessageUpdated:
		return reduceMessageUpdated(s, m.Data.Message), nil
	case MessageRemoved:
		return reduceMessageRemoved(s, m.Data), nil
	case PartUpdated:
		return reducePartUpdated(s, m.Data.Part), nil
	case PartDelta:
		return reducePartDelta(s, m), nil
	case ToolInputStarted:
		return reduceToolInputStarted(s, m.Data), nil
	case ToolInputDelta:
		return touchPart(s, m.Data.SessionID, m.Data.MessageID, m.Data.PartID), nil
	case ToolInputEnded:
		return touchPart(s, m.Data.SessionID, m.Data.MessageID, m.Data.PartID), nil
	case SessionDiff:
		if _, n := editSession(&s, m.Data.SessionID, false); n != nil {
			n.Diff = m.Data.Files
		}
		return s, nil
	case PermissionRequested:
		return reducePermissionRequested(s, m.Data)
	case PermissionReplied:
		return reducePermissionReplied(s, m.Data), nil
	case QuestionAsked:
		return reduceQuestionAsked(s, m.Data)
	case QuestionReplied:
		return reduceQuestionReplied(s, m.Data), nil
	case PermissionsLoaded:
		s.Prompts.Permissions = mergePermissions(m.Requests, s.Prompts.Permissions)
		return syncPrompts(s), nil
	case QuestionsLoaded:
		s.Prompts.Questions = mergeQuestions(m.Requests, s.Prompts.Questions)
		return syncPrompts(s), nil
	case CatalogLoaded:
		s.Models = ModelCatalog{Providers: m.Providers, Models: m.Models}
		return s, nil
	case SessionsLoaded:
		return reduceSessionsLoaded(s, m.Sessions), nil
	case MessagesLoaded:
		return reduceMessagesLoaded(s, m), nil
	case MessagesLoadFailed:
		return reduceMessagesLoadFailed(s, m)
	case ToastShown:
		return pushToast(s, m.Level, m.Text, m.At, m.Actions...)
	case ToastExpired:
		return dismissToast(s, m.ID), nil
	case UnknownEvent:
		return s, nil
	}
	return s, nil
}

// ---- copy-on-write helpers ----

// editSession returns a private copy of the session installed in s, creating
// it when create is true. It returns nil, nil when the session is not held.
func editSession(s *State, id string, create bool) (*SessionState, *SessionState) {
	old := s.Sessions[id]
	var n SessionState
	if old != nil {
		n = *old
		n.Messages = make(map[string]*MessageState, len(old.Messages)+1)
		for k, v := range old.Messages {
			n.Messages[k] = v
		}
		n.Order = append([]string(nil), old.Order...)
	} else if create {
		n = SessionState{Messages: map[string]*MessageState{}, Status: AgentIdle}
		n.Meta.ID = id
		n.Scroll.Pinned = true
	} else {
		return nil, nil
	}
	sessions := make(map[string]*SessionState, len(s.Sessions)+1)
	for k, v := range s.Sessions {
		sessions[k] = v
	}
	sessions[id] = &n
	s.Sessions = sessions
	return &n, &n
}

// eventSession edits the session an event applies to. Events for sessions the
// UI does not hold and is not showing are dropped, since opening one loads it.
func eventSession(s *State, id string) *SessionState {
	create := s.Route.Kind == RouteSession && s.Route.SessionID == id
	_, n := editSession(s, id, create)
	return n
}

// editMessage returns a private copy of a message of ss, creating a placeholder
// (appended to the order) when it is missing.
func editMessage(ss *SessionState, id string) *MessageState {
	var n MessageState
	if old := ss.Messages[id]; old != nil {
		n = *old
		n.Parts = append([]PartState(nil), old.Parts...)
	} else {
		n.Meta = wire.Message{ID: id, SessionID: ss.Meta.ID}
		ss.Order = append(ss.Order, id)
	}
	ss.Messages[id] = &n
	return &n
}

func partIndex(m *MessageState, id string) int {
	for i := range m.Parts {
		if m.Parts[i].Part.ID == id {
			return i
		}
	}
	return -1
}

// putPart replaces or inserts a part, keeping parts ordered by Ordinal and
// arrival order for equal ordinals.
func putPart(m *MessageState, p wire.Part) {
	m.Version++
	if i := partIndex(m, p.ID); i >= 0 {
		m.Parts[i] = PartState{Part: p, Version: m.Parts[i].Version + 1}
		return
	}
	at := sort.Search(len(m.Parts), func(i int) bool { return m.Parts[i].Part.Ordinal > p.Ordinal })
	m.Parts = append(m.Parts, PartState{})
	copy(m.Parts[at+1:], m.Parts[at:])
	m.Parts[at] = PartState{Part: p, Version: 1}
}

// ---- messages ----

func reduceMessageUpdated(s State, msg wire.Message) State {
	ss := eventSession(&s, msg.SessionID)
	if ss == nil {
		return s
	}
	old := ss.Messages[msg.ID]
	m := editMessage(ss, msg.ID)
	m.Meta = msg
	m.Version++
	if old == nil || (old.Meta.Seq == 0 && msg.Seq != 0) {
		repositionBySeq(ss, msg.ID, msg.Seq)
	}
	return s
}

// repositionBySeq places id before the first message with a greater Seq.
func repositionBySeq(ss *SessionState, id string, seq int64) {
	order := ss.Order[:0:0]
	for _, o := range ss.Order {
		if o != id {
			order = append(order, o)
		}
	}
	at := len(order)
	if seq > 0 {
		for i, o := range order {
			if mm := ss.Messages[o]; mm != nil && mm.Meta.Seq > seq {
				at = i
				break
			}
		}
	}
	order = append(order, "")
	copy(order[at+1:], order[at:])
	order[at] = id
	ss.Order = order
}

func reduceMessageRemoved(s State, d wire.MessageRemovedData) State {
	if old := s.Sessions[d.SessionID]; old == nil || old.Messages[d.MessageID] == nil {
		return s
	}
	_, ss := editSession(&s, d.SessionID, false)
	delete(ss.Messages, d.MessageID)
	order := ss.Order[:0:0]
	for _, o := range ss.Order {
		if o != d.MessageID {
			order = append(order, o)
		}
	}
	ss.Order = order
	return s
}

func reducePartUpdated(s State, p wire.Part) State {
	ss := eventSession(&s, p.SessionID)
	if ss == nil {
		return s
	}
	m := editMessage(ss, p.MessageID)
	if i := partIndex(m, p.ID); i >= 0 && m.Parts[i].Tracked && (p.Type == wire.PartText || p.Type == wire.PartReasoning) {
		// A commit can be shorter than the deltas received (a delta ahead of
		// the commit) or hold text whose delta has not arrived yet: show the
		// longer of the two while one is a prefix of the other.
		if shown, ok := longerPrefix(m.Parts[i].Streamed, p.Text()); ok {
			putTracked(m, p.WithText(shown), m.Parts[i].Streamed)
			return s
		}
	}
	putPart(m, p) // a full part overwrites any delta-built text
	return s
}

// putTracked stores p and follows its deltas from streamed.
func putTracked(m *MessageState, p wire.Part, streamed string) {
	putPart(m, p)
	j := partIndex(m, p.ID)
	m.Parts[j].Tracked, m.Parts[j].Streamed = true, streamed
}

// longerPrefix returns the longer of a and b when one is a prefix of the other.
func longerPrefix(a, b string) (string, bool) {
	switch {
	case strings.HasPrefix(a, b):
		return a, true
	case strings.HasPrefix(b, a):
		return b, true
	}
	return "", false
}

func reducePartDelta(s State, d PartDelta) State {
	ss := eventSession(&s, d.Data.SessionID)
	if ss == nil {
		return s
	}
	m := editMessage(ss, d.Data.MessageID)
	i := partIndex(m, d.Data.PartID)
	switch d.Kind {
	case DeltaText, DeltaReasoning:
		var p wire.Part
		if i >= 0 {
			p = m.Parts[i].Part
		} else {
			p = wire.Part{ID: d.Data.PartID, MessageID: d.Data.MessageID, SessionID: d.Data.SessionID,
				Ordinal: nextOrdinal(m), Type: wire.PartText}
			if d.Kind == DeltaReasoning {
				p.Type = wire.PartReasoning
			}
		}
		// The Core commits a new part on its first append, so its first
		// commit already holds the first delta, and a later commit can hold
		// text whose delta has not arrived yet. Deltas are joined in Streamed
		// apart from the stored text, and the part shows whichever is longer
		// while one is a prefix of the other (as the Web_App does).
		text, delta := p.Text(), d.Data.Delta
		var cur PartState
		if i >= 0 {
			cur = m.Parts[i]
		}
		var streamed, shown string
		switch {
		case cur.Tracked:
			streamed = cur.Streamed + delta
			var ok bool
			if shown, ok = longerPrefix(streamed, text); !ok {
				// Deltas were missed: the stored text wins until the next commit.
				m.Parts[i].Tracked, m.Parts[i].Streamed = false, ""
				return s
			}
		case i >= 0 && text == delta:
			streamed, shown = delta, text // the first commit holds this delta
		default:
			streamed = text + delta // a new part, or one first seen mid-stream
			shown = streamed
		}
		putTracked(m, p.WithText(shown), streamed)
	case DeltaToolOutput:
		if i < 0 {
			return s
		}
		putPart(m, appendToolOutput(m.Parts[i].Part, d.Data.Delta))
	}
	return s
}

func nextOrdinal(m *MessageState) int {
	if len(m.Parts) == 0 {
		return 0
	}
	return m.Parts[len(m.Parts)-1].Part.Ordinal + 1
}

// appendToolOutput appends delta to the string output of a tool part.
func appendToolOutput(p wire.Part, delta string) wire.Part {
	obj := map[string]json.RawMessage{}
	if len(p.Data) > 0 {
		_ = json.Unmarshal(p.Data, &obj)
		if obj == nil {
			obj = map[string]json.RawMessage{}
		}
	}
	var cur string
	if raw, ok := obj["output"]; ok && json.Unmarshal(raw, &cur) != nil {
		return p // structured output: a delta cannot extend it
	}
	obj["output"], _ = json.Marshal(cur + delta)
	p.Data, _ = json.Marshal(obj)
	p.Raw = nil
	return p
}

func reduceToolInputStarted(s State, d wire.ToolInputStartedData) State {
	ss := eventSession(&s, d.SessionID)
	if ss == nil {
		return s
	}
	m := editMessage(ss, d.MessageID)
	if partIndex(m, d.PartID) >= 0 {
		m.Version++
		m.Parts[partIndex(m, d.PartID)].Version++
		return s
	}
	data, _ := json.Marshal(map[string]string{"tool": d.Tool, "status": "pending"})
	putPart(m, wire.Part{ID: d.PartID, MessageID: d.MessageID, SessionID: d.SessionID,
		Ordinal: nextOrdinal(m), Type: wire.PartTool, CallID: d.CallID, Data: data})
	return s
}

// touchPart marks a part and its message dirty without changing content.
func touchPart(s State, sessionID, messageID, partID string) State {
	old := s.Sessions[sessionID]
	if old == nil || old.Messages[messageID] == nil || partIndex(old.Messages[messageID], partID) < 0 {
		return s
	}
	_, ss := editSession(&s, sessionID, false)
	m := editMessage(ss, messageID)
	m.Version++
	m.Parts[partIndex(m, partID)].Version++
	return s
}

// ---- reload ----

func reduceResync(s State) (State, []Effect) {
	var effs []Effect
	if s.Route.Kind == RouteSession {
		id := s.Route.SessionID
		if _, ss := editSession(&s, id, true); ss != nil {
			ss.Loading = LoadLoading // the previous timeline stays until the reload arrives
		}
		effs = append(effs, NewEffect(EffLoadMessages, "session_id", id))
	}
	effs = append(effs, NewEffect(EffLoadPermissions), NewEffect(EffLoadQuestions), NewEffect(EffLoadSessions))
	return s, effs
}

func reduceMessagesLoaded(s State, m MessagesLoaded) State {
	ss := eventSession(&s, m.SessionID)
	if ss == nil {
		return s
	}
	oldMsgs := ss.Messages
	ss.Messages = make(map[string]*MessageState, len(m.Messages))
	ss.Order = make([]string, 0, len(m.Messages))
	for _, mw := range m.Messages {
		n := &MessageState{Meta: mw.Message, Version: 1}
		var oldM *MessageState
		if oldM = oldMsgs[mw.Message.ID]; oldM != nil {
			n.Version = oldM.Version + 1
		}
		for _, p := range mw.Parts {
			ps := PartState{Part: p, Version: 1}
			if oldM != nil {
				if i := partIndex(oldM, p.ID); i >= 0 {
					ps.Version = oldM.Parts[i].Version + 1
				}
			}
			n.Parts = append(n.Parts, ps)
		}
		sort.SliceStable(n.Parts, func(i, j int) bool { return n.Parts[i].Part.Ordinal < n.Parts[j].Part.Ordinal })
		if _, dup := ss.Messages[n.Meta.ID]; !dup {
			ss.Order = append(ss.Order, n.Meta.ID)
		}
		ss.Messages[n.Meta.ID] = n
	}
	ss.Loading = LoadLoaded
	return s
}

func reduceMessagesLoadFailed(s State, m MessagesLoadFailed) (State, []Effect) {
	ss := eventSession(&s, m.SessionID)
	if ss == nil {
		return s, nil
	}
	ss.Loading = LoadFailed // Order and Messages stay as they were
	var effs []Effect
	if m.Attempt <= MaxLoadRetries {
		effs = append(effs, NewEffect(EffRetryLoad, "session_id", m.SessionID,
			"attempt", strconv.Itoa(m.Attempt+1), "delay_ms", strconv.Itoa(LoadRetryDelayMS)))
	}
	if m.Attempt <= 1 || m.Attempt > MaxLoadRetries {
		text := "Could not reload the session messages"
		if m.Reason != "" {
			text += ": " + m.Reason
		}
		var te []Effect
		s, te = pushToast(s, ToastError, ErrorToastText(text), 0)
		effs = append(effs, te...)
	}
	return s, effs
}

// ---- sessions ----

func upsertSessionInfo(s State, info wire.SessionInfo) State {
	list := append([]SessionSummary(nil), s.SessionList...)
	sum := SessionSummary{ID: info.ID, Title: info.Title, ParentID: info.ParentID, TimeUpdated: info.TimeUpdated, Busy: info.Busy}
	found := false
	for i := range list {
		if list[i].ID == info.ID {
			list[i], found = sum, true
		}
	}
	if !found {
		list = append(list, sum)
	}
	sortSummaries(list)
	s.SessionList = list
	if s.Sessions[info.ID] != nil {
		_, ss := editSession(&s, info.ID, false)
		ss.Meta = info
		ss.Reverted = info.Revert
		switch {
		case info.Busy && (ss.Status == AgentIdle || ss.Status == AgentError || ss.Status == ""):
			ss.Status = AgentBusy
		case !info.Busy && ss.Status == AgentBusy:
			ss.Status = AgentIdle
		}
	}
	return s
}

func sortSummaries(l []SessionSummary) {
	sort.SliceStable(l, func(i, j int) bool { return l[i].TimeUpdated > l[j].TimeUpdated })
}

func reduceSessionsLoaded(s State, infos []wire.SessionInfo) State {
	s.SessionList = nil
	for _, in := range infos {
		s.SessionList = append(s.SessionList, SessionSummary{ID: in.ID, Title: in.Title,
			ParentID: in.ParentID, TimeUpdated: in.TimeUpdated, Busy: in.Busy})
	}
	sortSummaries(s.SessionList)
	return s
}

func reduceSessionDeleted(s State, id string) State {
	list := make([]SessionSummary, 0, len(s.SessionList))
	for _, x := range s.SessionList {
		if x.ID != id {
			list = append(list, x)
		}
	}
	s.SessionList = list
	if _, ok := s.Sessions[id]; ok {
		sessions := make(map[string]*SessionState, len(s.Sessions))
		for k, v := range s.Sessions {
			if k != id {
				sessions[k] = v
			}
		}
		s.Sessions = sessions
	}
	s.Prompts = PromptQueues{
		Permissions: filterPerms(s.Prompts.Permissions, func(p wire.PermissionRequest) bool { return p.SessionID != id }),
		Questions:   filterQuestions(s.Prompts.Questions, func(q wire.QuestionRequest) bool { return q.SessionID != id }),
	}
	s = syncPrompts(s)
	if s.Route.Kind == RouteSession && s.Route.SessionID == id {
		s.Route = Route{Kind: RouteHome}
	}
	return s
}

func isOpen(s State, id string) bool {
	return s.Route.Kind == RouteSession && s.Route.SessionID == id
}

func sessionLabel(s State, id string) string {
	if ss := s.Sessions[id]; ss != nil && strings.TrimSpace(ss.Meta.Title) != "" {
		return ss.Meta.Title
	}
	for _, x := range s.SessionList {
		if x.ID == id && strings.TrimSpace(x.Title) != "" {
			return x.Title
		}
	}
	return id
}

func reduceSessionIdle(s State, d wire.SessionIdleData) (State, []Effect) {
	if s.Sessions[d.SessionID] != nil {
		_, ss := editSession(&s, d.SessionID, false)
		ss.Status = AgentIdle
		ss.Retry = nil
	}
	kind := NotifyTurnDone
	if sessionParent(s, d.SessionID) != "" {
		kind = NotifySubagentDone // a subagent session is a child session (Requirement 21.154)
	}
	if isOpen(s, d.SessionID) {
		return s, notifyEffects(s, kind, sessionLabel(s, d.SessionID), "finished")
	}
	s, effs := pushToast(s, ToastInfo, sessionLabel(s, d.SessionID)+" finished", 0)
	return s, append(effs, notifyEffects(s, kind, sessionLabel(s, d.SessionID), "finished")...)
}

func reduceSessionError(s State, m SessionError) (State, []Effect) {
	text := ErrorText(m.Data.Error)
	if ss := eventSession(&s, m.Data.SessionID); ss != nil {
		ss.Status = AgentError
		ss.Retry = nil
		ss.Errors = append(append([]SessionErrorRow(nil), ss.Errors...),
			SessionErrorRow{ProviderID: m.Data.ProviderID, ModelID: m.Data.ModelID, Text: text, At: m.At})
	}
	var act ToastAction
	if ss := s.Sessions[m.Data.SessionID]; ss != nil {
		act = ToastAction{Label: GoToErrorLabel, Action: ActGoToError, Args: map[string]string{
			ToastArgSession: m.Data.SessionID, ToastArgAnchor: ErrorRowAnchorPrefix + strconv.Itoa(len(ss.Errors)-1)}}
	}
	s, effs := pushToast(s, ToastError, ErrorToastText(text), m.At, toastActions(act)...)
	return s, append(effs, notifyEffects(s, NotifyError, sessionLabel(s, m.Data.SessionID), ErrorToastText(text))...)
}

// sessionParent returns the parent session id of a session, "" for a top-level
// or unknown session.
func sessionParent(s State, id string) string {
	if ss := s.Sessions[id]; ss != nil && ss.Meta.ParentID != "" {
		return ss.Meta.ParentID
	}
	for _, x := range s.SessionList {
		if x.ID == id {
			return x.ParentID
		}
	}
	return ""
}

// ErrorText extracts a readable message from an error payload: a JSON string,
// an object with "message" (or "error.message"), or the raw JSON.
func ErrorText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "unknown error"
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var obj struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if obj.Message != "" {
			return obj.Message
		}
		if obj.Error.Message != "" {
			return obj.Error.Message
		}
	}
	return string(raw)
}

// truncateRunes returns s unchanged when it has at most n characters, else its
// first n-1 characters followed by an ellipsis.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ---- prompts ----

func filterPerms(in []wire.PermissionRequest, keep func(wire.PermissionRequest) bool) []wire.PermissionRequest {
	out := make([]wire.PermissionRequest, 0, len(in))
	for _, p := range in {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}

func filterQuestions(in []wire.QuestionRequest, keep func(wire.QuestionRequest) bool) []wire.QuestionRequest {
	out := make([]wire.QuestionRequest, 0, len(in))
	for _, q := range in {
		if keep(q) {
			out = append(out, q)
		}
	}
	return out
}

// mergePermissions puts the loaded requests first, in Core order, then keeps
// requests received by event that the load did not list. A loaded request
// replaces the shown one with the same id.
func mergePermissions(loaded, cur []wire.PermissionRequest) []wire.PermissionRequest {
	out := append([]wire.PermissionRequest(nil), loaded...)
	seen := map[string]bool{}
	for _, p := range loaded {
		seen[p.ID] = true
	}
	for _, p := range cur {
		if !seen[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

func mergeQuestions(loaded, cur []wire.QuestionRequest) []wire.QuestionRequest {
	out := append([]wire.QuestionRequest(nil), loaded...)
	seen := map[string]bool{}
	for _, q := range loaded {
		seen[q.ID] = true
	}
	for _, q := range cur {
		if !seen[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

// syncPrompts recomputes the pending counts and the waiting statuses.
func syncPrompts(s State) State {
	perm := map[string]bool{}
	ques := map[string]bool{}
	for _, p := range s.Prompts.Permissions {
		perm[p.SessionID] = true
	}
	for _, q := range s.Prompts.Questions {
		ques[q.SessionID] = true
	}
	s.Pending = PendingCounts(s.Prompts)
	for id, ss := range s.Sessions {
		want := ss.Status
		switch {
		case perm[id]:
			want = AgentWaitingPermission
		case ques[id]:
			want = AgentWaitingAnswer
		case ss.Status == AgentWaitingPermission || ss.Status == AgentWaitingAnswer:
			want = AgentBusy
		}
		if want != ss.Status {
			_, n := editSession(&s, id, false)
			n.Status = want
		}
	}
	return s
}

func reducePermissionRequested(s State, p wire.PermissionRequest) (State, []Effect) {
	list, replaced := UpsertPermission(s.Prompts.Permissions, p)
	s.Prompts.Permissions = list
	s = syncPrompts(s)
	if replaced {
		return s, nil
	}
	label := sessionLabel(s, p.SessionID)
	notify := notifyEffects(s, NotifyPermission, label, "needs permission")
	if isOpen(s, p.SessionID) {
		return s, notify
	}
	s, effs := pushToast(s, ToastWarning, label+" needs permission", 0, requestAction(s, p.SessionID, ""))
	return s, append(effs, notify...)
}

func reducePermissionReplied(s State, d wire.PermissionRepliedData) State {
	s.Prompts.Permissions = filterPerms(s.Prompts.Permissions, func(p wire.PermissionRequest) bool { return p.ID != d.ID })
	return syncPrompts(s)
}

func reduceQuestionAsked(s State, q wire.QuestionRequest) (State, []Effect) {
	list, replaced := UpsertQuestion(s.Prompts.Questions, q)
	s.Prompts.Questions = list
	s = syncPrompts(s)
	if replaced {
		return s, nil
	}
	label := sessionLabel(s, q.SessionID)
	notify := notifyEffects(s, NotifyQuestion, label, "needs an answer")
	if isOpen(s, q.SessionID) {
		return s, notify
	}
	s, effs := pushToast(s, ToastWarning, label+" needs an answer", 0, requestAction(s, q.SessionID, q.CallID))
	return s, append(effs, notify...)
}

func reduceQuestionReplied(s State, d wire.QuestionRepliedData) State {
	s.Prompts.Questions = filterQuestions(s.Prompts.Questions, func(q wire.QuestionRequest) bool { return q.ID != d.ID })
	return syncPrompts(s)
}

// ---- toasts ----

// pushToast adds a toast. Non-error toasts expire ToastTTLMS after at (an
// expire effect is returned); error toasts stay until dismissed. At most
// MaxToasts are kept, dropping the oldest non-error toast first.
func pushToast(s State, level ToastLevel, text string, at int64, actions ...ToastAction) (State, []Effect) {
	t := Toast{ID: s.NextToastID + 1, Level: level, Text: text, Actions: actions}
	s.NextToastID = t.ID
	var effs []Effect
	if level != ToastError {
		t.ExpiresAt = at + ToastTTLMS
		effs = append(effs, NewEffect(EffExpireToast, "toast_id", strconv.Itoa(t.ID), "after_ms", strconv.Itoa(ToastTTLMS)))
	}
	list := AddToast(s.Toasts, t)
	s.Toasts = list
	return s, effs
}

func dismissToast(s State, id int) State {
	out := make([]Toast, 0, len(s.Toasts))
	for _, t := range s.Toasts {
		if t.ID != id {
			out = append(out, t)
		}
	}
	s.Toasts = out
	return s
}

// Labels and action ids of the toast buttons. The ids are the keys.Action ids of
// `Go to error` and `Go to request`; the store cannot import keys.
const (
	GoToErrorLabel   = "Go to error"
	GoToRequestLabel = "Go to request"
	ActGoToError     = "timeline.goto_error"
	ActGoToRequest   = "timeline.goto_request"
)

func toastActions(a ToastAction) []ToastAction {
	if a.Label == "" {
		return nil
	}
	return []ToastAction{a}
}

// requestAction is the `Go to request` button of a pending-prompt notice. The
// anchor is the row of the tool call the request belongs to when the session
// holds it, else empty (the Session_View finds the row when it shows).
func requestAction(s State, sessionID, callID string) ToastAction {
	args := map[string]string{ToastArgSession: sessionID}
	if ss := s.Sessions[sessionID]; ss != nil && callID != "" {
		for _, m := range ss.OrderedMessages() {
			for _, ps := range m.Parts {
				if ps.Part.CallID == callID {
					args[ToastArgAnchor] = m.Meta.ID + "/" + ps.Part.ID
				}
			}
		}
	}
	return ToastAction{Label: GoToRequestLabel, Action: ActGoToRequest, Args: args}
}
