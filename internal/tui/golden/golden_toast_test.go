package golden

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// A toast with an action draws a `[Go to request]` button after its text; the
// toast without one next to it is drawn as before (Requirement 21.82).
func TestExt21ToastButton(t *testing.T) {
	eachSize(t, "ext21_toast_button", func(t *testing.T, sz size) *app.Headless {
		h := newExt21App(t, sz, ext21Opts{})
		h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
		h.Send(store.ToastShown{Level: store.ToastInfo, Text: "Saved", At: 1})
		h.Send(store.ToastShown{Level: store.ToastWarning, Text: "Work needs permission", At: 1, Actions: []store.ToastAction{{
			Label: store.GoToRequestLabel, Action: store.ActGoToRequest,
			Args: map[string]string{store.ToastArgSession: session1}}}})
		return h
	})
}
