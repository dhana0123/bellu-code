package app

import (
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Pending badges (Requirements 21.16 and 21.161). A session with pending
// permission or question requests shows its request count in the `warning`
// token on its Session_Tab, on its row of the Home_View recent list and on its
// row of the Open Dialog. The count is store.State.PendingCount, which the
// reducer sets from the same message that adds or removes the request, so the
// badges follow permission.requested, permission.replied, question.asked and
// question.replied in the frame that message produces, well inside 100 ms.

// PendingTabBadge is the badge text on a Session_Tab: the count in
// parentheses. It is empty for no pending request.
func PendingTabBadge(n int) string {
	if n <= 0 {
		return ""
	}
	return "(" + strconv.Itoa(n) + ")"
}

// PendingRowBadge is the badge text on a list row: "[N pending]". It is empty
// for no pending request.
func PendingRowBadge(n int) string {
	if n <= 0 {
		return ""
	}
	return "[" + strconv.Itoa(n) + " pending]"
}

// tabBadge is the painted badge of the tab of session id, with a leading
// space, or "".
func tabBadge(st store.State, id string) string {
	b := PendingTabBadge(st.PendingCount(id))
	if b == "" {
		return ""
	}
	return " " + PaintIn(st.Theme.Colors, "warning", b)
}
