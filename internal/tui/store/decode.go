package store

import (
	"encoding/json"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/tui/api"
)

// Decode turns one Event_Stream event into a Msg. now is the receive time in
// unix milliseconds. Event types the UI does not handle become UnknownEvent;
// a handled type with an undecodable payload returns an error.
func Decode(typ string, data json.RawMessage, now int64) (Msg, error) {
	dec := func(v any) error {
		if err := json.Unmarshal(data, v); err != nil {
			return fmt.Errorf("decode %s: %w", typ, err)
		}
		return nil
	}
	switch typ {
	case event.TypeServerConnected:
		return ServerConnected{}, nil
	case event.TypeServerHeartbeat:
		return ServerHeartbeat{At: now}, nil
	case event.TypeServerResync:
		m := ServerResync{}
		return m, optional(data, &m.Data, dec)
	case event.TypeSessionCreated:
		m := SessionCreated{}
		return m, dec(&m.Data)
	case event.TypeSessionUpdated:
		m := SessionUpdated{}
		return m, dec(&m.Data)
	case event.TypeSessionDeleted:
		m := SessionDeleted{}
		return m, dec(&m.Data)
	case event.TypeSessionIdle:
		m := SessionIdle{}
		return m, dec(&m.Data)
	case event.TypeSessionError:
		m := SessionError{At: now}
		return m, dec(&m.Data)
	case event.TypeSessionRetry:
		m := SessionRetry{}
		return m, dec(&m.Data)
	case event.TypeMessageUpdated:
		m := MessageUpdated{}
		return m, dec(&m.Data)
	case event.TypeMessageRemoved:
		m := MessageRemoved{}
		return m, dec(&m.Data)
	case event.TypeMessagePartUpdate:
		m := PartUpdated{}
		return m, dec(&m.Data)
	case event.TypeTextDelta:
		m := PartDelta{Kind: DeltaText}
		return m, dec(&m.Data)
	case event.TypeReasoningDelta:
		m := PartDelta{Kind: DeltaReasoning}
		return m, dec(&m.Data)
	case event.TypeToolOutputDelta:
		m := PartDelta{Kind: DeltaToolOutput}
		return m, dec(&m.Data)
	case event.TypeToolInputStarted:
		m := ToolInputStarted{}
		return m, dec(&m.Data)
	case event.TypeToolInputDelta:
		m := ToolInputDelta{}
		return m, dec(&m.Data)
	case event.TypeToolInputEnded:
		m := ToolInputEnded{}
		return m, dec(&m.Data)
	case event.TypeSessionDiff:
		m := SessionDiff{}
		return m, dec(&m.Data)
	case event.TypePermissionAsked:
		m := PermissionRequested{}
		return m, dec(&m.Data)
	case event.TypePermissionReplied:
		m := PermissionReplied{}
		return m, dec(&m.Data)
	case event.TypeQuestionAsked:
		m := QuestionAsked{}
		return m, dec(&m.Data)
	case event.TypeQuestionReplied:
		m := QuestionReplied{}
		return m, dec(&m.Data)
	}
	return UnknownEvent{Type: typ}, nil
}

// optional decodes data only when it is non-empty.
func optional(data json.RawMessage, v any, dec func(any) error) error {
	if len(data) == 0 {
		return nil
	}
	return dec(v)
}

// FromAPI maps a message of the api package (EventMsg, StreamConnMsg,
// UnknownEvent) to a store Msg. ok is false for other values and for events
// whose payload cannot be decoded; those are dropped.
func FromAPI(v any, now int64) (m Msg, ok bool) {
	switch x := v.(type) {
	case api.StreamConnMsg:
		st := ConnReconnecting
		if x.State == api.StreamConnected {
			st = ConnConnected
		}
		return ConnChanged{State: st}, true
	case api.UnknownEvent:
		return UnknownEvent{Type: x.Type}, true
	case api.EventMsg:
		msg, err := Decode(x.Type, x.Data, now)
		return msg, err == nil
	}
	return nil, false
}
