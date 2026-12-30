package store

import "github.com/dhana0123/bellu-code/internal/tui/wire"

// Msg is any input to Reduce. Event messages wrap wire payloads one to one;
// the api package decodes the Event_Stream into them.
type Msg interface{ isMsg() }

type msg struct{}

func (msg) isMsg() {}

// ---- connection ----

// ConnChanged reports the Event_Stream connection state.
type ConnChanged struct {
	msg
	State ConnState
}

// ---- Event_Stream events ----

type ServerConnected struct{ msg }

// ServerHeartbeat carries the receive time (unix ms) supplied by the caller.
type ServerHeartbeat struct {
	msg
	At int64
}

type ServerResync struct {
	msg
	Data wire.ServerResyncData
}

type SessionCreated struct {
	msg
	Data wire.SessionData
}

type SessionUpdated struct {
	msg
	Data wire.SessionData
}

type SessionDeleted struct {
	msg
	Data wire.SessionDeletedData
}

type SessionIdle struct {
	msg
	Data wire.SessionIdleData
}

// SessionError carries the time (unix ms) supplied by the caller for toast expiry.
type SessionError struct {
	msg
	Data wire.SessionErrorData
	At   int64
}

type SessionRetry struct {
	msg
	Data wire.SessionRetryData
}

type MessageUpdated struct {
	msg
	Data wire.MessageUpdatedData
}

type MessageRemoved struct {
	msg
	Data wire.MessageRemovedData
}

// PartUpdated carries a full part.
type PartUpdated struct {
	msg
	Data wire.PartUpdatedData
}

// DeltaKind says which stream a PartDelta came from.
type DeltaKind int

const (
	DeltaText DeltaKind = iota
	DeltaReasoning
	DeltaToolOutput
)

// PartDelta carries text to append to a part.
type PartDelta struct {
	msg
	Kind DeltaKind
	Data wire.PartDeltaData
}

type ToolInputStarted struct {
	msg
	Data wire.ToolInputStartedData
}

type ToolInputDelta struct {
	msg
	Data wire.ToolInputDeltaData
}

type ToolInputEnded struct {
	msg
	Data wire.ToolInputEndedData
}

type SessionDiff struct {
	msg
	Data wire.SessionDiffData
}

type PermissionRequested struct {
	msg
	Data wire.PermissionRequest
}

type PermissionReplied struct {
	msg
	Data wire.PermissionRepliedData
}

type QuestionAsked struct {
	msg
	Data wire.QuestionRequest
}

type QuestionReplied struct {
	msg
	Data wire.QuestionRepliedData
}

// UnknownEvent is an event type the UI does not know. Reduce ignores it.
type UnknownEvent struct {
	msg
	Type string
}

// ---- results of effects ----

// MessagesLoaded is the result of EffLoadMessages.
type MessagesLoaded struct {
	msg
	SessionID string
	Messages  []wire.MessageWithParts
}

// MessagesLoadFailed reports a failed EffLoadMessages. Attempt starts at 1.
type MessagesLoadFailed struct {
	msg
	SessionID string
	Attempt   int
	Reason    string
}

// PermissionsLoaded replaces the pending permission queue.
type PermissionsLoaded struct {
	msg
	Requests []wire.PermissionRequest
}

// QuestionsLoaded replaces the pending question queue.
type QuestionsLoaded struct {
	msg
	Requests []wire.QuestionRequest
}

// SessionsLoaded replaces the session list.
type SessionsLoaded struct {
	msg
	Sessions []wire.SessionInfo
}

// ---- UI inputs ----

// Resized reports the terminal size.
type Resized struct {
	msg
	Size Size
}

// FocusChanged reports terminal focus.
type FocusChanged struct {
	msg
	Focused bool
}

// Navigate changes the route.
type Navigate struct {
	msg
	Route Route
}

// ToastShown asks for a toast. At is the current time in unix ms.
type ToastShown struct {
	msg
	Level ToastLevel
	Text  string
	At    int64
	// Actions are optional buttons (Requirement 21.82).
	Actions []ToastAction
}

// ToastExpired removes a toast.
type ToastExpired struct {
	msg
	ID int
}

// DialogOpened and DialogClosed push and pop the dialog stack.
type DialogOpened struct {
	msg
	Dialog DialogState
}

type DialogClosed struct{ msg }
