package store

import (
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Limits shared by the reducer and selectors.
const (
	MaxQueuedPrompts = 20
	MaxRecentModels  = 5
	MaxToasts        = 3
)

// ConnState is the Event_Stream connection state.
type ConnState int

const (
	ConnReconnecting ConnState = iota
	ConnConnected
)

// RouteKind names a top-level view.
type RouteKind int

const (
	RouteHome RouteKind = iota
	RouteSession
	RoutePage
)

// Route is the current view. SessionID is set for RouteSession, Page for RoutePage.
type Route struct {
	Kind      RouteKind
	SessionID string
	Page      string
}

// AgentState is the status of a session's agent.
type AgentState string

const (
	AgentIdle              AgentState = "idle"
	AgentBusy              AgentState = "busy"
	AgentWaitingPermission AgentState = "waiting_permission"
	AgentWaitingAnswer     AgentState = "waiting_answer"
	AgentError             AgentState = "error"
)

// LoadState is the load status of a session's messages.
type LoadState int

const (
	LoadNone LoadState = iota
	LoadLoading
	LoadLoaded
	LoadFailed
)

// PartState is a part with a version bumped on every change, so the timeline
// can mark only the changed row dirty.
type PartState struct {
	Part    wire.Part
	Version int
	// Streamed holds every text delta of the part joined in order, from its
	// first delta; Tracked is false when the part is not followed (see
	// reducePartDelta). It keeps a delta that a commit already holds from
	// showing twice.
	Streamed string
	Tracked  bool
}

// MessageState is a message with its parts in arrival order.
type MessageState struct {
	Meta    wire.Message
	Parts   []PartState
	Version int
}

// QueuedPrompt is a prompt waiting in the Core queue.
type QueuedPrompt struct {
	ID   string
	Text string
}

// ScrollState is the timeline scroll position. Pinned means at the bottom.
type ScrollState struct {
	AnchorRow  string
	AnchorLine int
	Pinned     bool
	NewBelow   bool
}

// ThinkingMode says how reasoning blocks show in the Timeline. The zero value
// is collapsed, the way reasoning rows render by default.
type ThinkingMode int

// Thinking modes. The toggle cycles shown, collapsed, hidden, shown.
const (
	ThinkCollapsed ThinkingMode = iota
	ThinkShown
	ThinkHidden
)

// Next returns the mode after m in the cycle shown, collapsed, hidden.
func (m ThinkingMode) Next() ThinkingMode {
	switch m {
	case ThinkShown:
		return ThinkCollapsed
	case ThinkCollapsed:
		return ThinkHidden
	}
	return ThinkShown
}

// String names the mode for toasts and the status line.
func (m ThinkingMode) String() string {
	switch m {
	case ThinkShown:
		return "shown"
	case ThinkHidden:
		return "hidden"
	}
	return "collapsed"
}

// ExpandState records which timeline items are expanded. Keys are row ids.
type ExpandState struct {
	// Thinking is the Thinking_Mode. Reasoning (the global expand flag) is kept
	// in step with it by timeline.ToggleThinking.
	Thinking   ThinkingMode
	Reasoning  bool
	Tools      bool
	Timestamps bool
	Rows       map[string]bool
}

// SessionState is everything the UI keeps for one session.
type SessionState struct {
	Meta       wire.SessionInfo
	Order      []string
	Messages   map[string]*MessageState
	Status     AgentState
	Reverted   *wire.Revert
	Queue      []QueuedPrompt
	Compacting bool
	Loading    LoadState
	Scroll     ScrollState
	Expand     ExpandState
	Draft      string
	Diff       []wire.FileChange
	// Retry is the pending provider retry notice, nil when none.
	Retry *wire.SessionRetryData
	// Errors are the session.error notices appended to the timeline, oldest first.
	Errors []SessionErrorRow
}

// SessionErrorRow is one session.error notice shown as a timeline row.
type SessionErrorRow struct {
	ProviderID string
	ModelID    string
	Text       string
	At         int64
}

// SessionSummary is one entry of the session list.
type SessionSummary struct {
	ID          string
	Title       string
	ParentID    string
	TimeUpdated int64
	Busy        bool
}

// Project is a project of the project list.
type Project struct {
	ID   string
	Name string
	Path string
}

// ModelCatalog is the provider and model catalog.
type ModelCatalog struct {
	Providers []wire.ProviderEntry
	Models    []wire.ModelEntry
}

// ModelSelection is the active model and reasoning effort.
type ModelSelection struct {
	Model  wire.ModelRef
	Effort string
}

// PromptQueues hold pending permission and question requests in arrival order.
type PromptQueues struct {
	Permissions []wire.PermissionRequest
	Questions   []wire.QuestionRequest
}

// ToastLevel is the severity of a toast.
type ToastLevel int

const (
	ToastInfo ToastLevel = iota
	ToastSuccess
	ToastWarning
	ToastError
)

// Toast is a transient message. ExpiresAt is unix milliseconds, 0 for none
// (errors persist until dismissed).
type Toast struct {
	ID        int
	Level     ToastLevel
	Text      string
	ExpiresAt int64
	// Actions are the buttons of the toast (Requirement 21.82), none for a
	// plain toast.
	Actions []ToastAction
}

// ToastAction is a button of a toast. Action is a keys.Action id the root runs
// when the button is clicked or activated by key. Args carry what the action
// needs: "session_id" names the session to open and "anchor" the Timeline row
// to go to. The anchor is empty when the row is not known yet; the Session_View
// then finds it when the session shows.
type ToastAction struct {
	Label  string
	Action string
	Args   map[string]string
}

// Keys of ToastAction.Args.
const (
	ToastArgSession = "session_id"
	ToastArgAnchor  = "anchor"
)

// ErrorRowAnchorPrefix starts the Anchor of the Timeline row of the n-th
// session.error of a session: the prefix followed by n (from 0).
const ErrorRowAnchorPrefix = "x/error/"

// DialogKind names a dialog.
type DialogKind string

// DialogState is one dialog of the stack. Args carry dialog-specific data.
type DialogState struct {
	Kind   DialogKind
	Args   map[string]string
	Cursor int
	Filter string
}

// ThemeState is the active theme.
type ThemeState struct {
	Name       string
	Mode       string // light | dark
	Background string // terminal background hint, "" when unknown
	// Colors is the theme the views paint with: the Terminal theme or a custom
	// theme. nil means the Bellu theme.
	Colors *theme.Theme
}

// Size is the terminal size in cells.
type Size struct{ Width, Height int }

// SetupStatus is the Core setup status.
type SetupStatus struct {
	Known         bool
	HasProvider   bool
	NeedsOnboard  bool
	Notices       []string
	LastHeartbeat int64
}

// UpdateBanner is an available application update.
type UpdateBanner struct {
	Version string
	URL     string
	// Installed is true once the update was installed and a restart is needed.
	Installed bool
}

// State is the whole UI state. Reduce returns a new State; it never mutates
// its input in place.
type State struct {
	Conn        ConnState
	Route       Route
	Sessions    map[string]*SessionState
	SessionList []SessionSummary
	Projects    []Project
	Agents      []wire.AgentEntry
	ActiveAgent string
	Models      ModelCatalog
	Selection   ModelSelection
	Recent      []wire.ModelRef
	Favorites   map[wire.ModelRef]bool
	Prompts     PromptQueues
	Pending     map[string]int
	Toasts      []Toast
	NextToastID int
	Dialogs     []DialogState
	Prefs       prefs.Prefs
	Theme       ThemeState
	Size        Size
	Setup       SetupStatus
	Update      *UpdateBanner
	Focused     bool
	// TabNav holds the Unread_Marks, the Tab_History and a copy of the open
	// Session_Tabs (ext_tabs.go). The zero value is empty.
	TabNav TabNav
}

// NewState returns the initial state: reconnecting, Home route, empty maps.
func NewState() State {
	return State{
		Conn:      ConnReconnecting,
		Route:     Route{Kind: RouteHome},
		Sessions:  map[string]*SessionState{},
		Favorites: map[wire.ModelRef]bool{},
		Pending:   map[string]int{},
		Prefs:     prefs.Default(),
		Focused:   true,
	}
}
