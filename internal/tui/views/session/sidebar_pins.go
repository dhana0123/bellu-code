package session

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// sidebarPinLimit is the most pinned sessions the sidebar section lists.
const sidebarPinLimit = 8

func init() {
	AddSidebarSection("pinned", 10, pinnedSidebar)
}

// pinnedSidebar lists the pinned sessions that still exist, in the order they
// were pinned, each with the pin mark (Requirement 21.61). It is empty, and so
// hidden, when nothing is pinned.
func pinnedSidebar(env app.Env, _ string, w int) []string {
	pins := dialogs.Pins().List()
	if len(pins) == 0 {
		return nil
	}
	title := map[string]string{}
	for _, s := range env.State.SessionList {
		title[s.ID] = s.Title
	}
	var out []string
	for _, id := range pins {
		t, ok := title[id]
		if !ok {
			continue // a pin for a session that no longer exists is not shown
		}
		if strings.TrimSpace(t) == "" {
			t = "(untitled)"
		}
		out = append(out, dialogs.PinMark+" "+t)
		if len(out) == sidebarPinLimit {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return append([]string{dialogs.PinnedHeading}, out...)
}
