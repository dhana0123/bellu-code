package component

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func sessionUpdated(in wire.SessionInfo) store.Msg {
	return store.SessionUpdated{Data: wire.SessionData{Session: in}}
}

func navigateTo(id string) store.Navigate {
	return store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}}
}
