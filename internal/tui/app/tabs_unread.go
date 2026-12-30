package app

import (
	"os"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Unread_Marks and the commands that walk them (Requirements 21.6 to 21.8).
// The marks live in store.TabNav; the reducer sets them from session.idle and
// session.error, and activating a tab clears its mark.

// Paint returns s in the foreground color of a Bellu_Theme token, dark mode,
// 24-bit. NO_COLOR or an unknown token leaves s unchanged.
func Paint(tok theme.Token, s string) string { return PaintIn(nil, tok, s) }

// PaintIn is Paint with the theme of the state (nil: Bellu).
func PaintIn(th *theme.Theme, tok theme.Token, s string) string {
	if s == "" || os.Getenv("NO_COLOR") != "" {
		return s
	}
	th = theme.Or(th)
	if th == nil {
		return s
	}
	c, err := th.Color(theme.Dark, tok)
	if err != nil {
		return s
	}
	return "\x1b[38;2;" + itoa(int(c.R)) + ";" + itoa(int(c.G)) + ";" + itoa(int(c.B)) + "m" + s + "\x1b[0m"
}

// BGIn is the background SGR of tok in th, "" without color.
func BGIn(th *theme.Theme, tok theme.Token) string {
	if os.Getenv("NO_COLOR") != "" {
		return ""
	}
	th = theme.Or(th)
	if th == nil {
		return ""
	}
	c, err := th.Color(theme.Dark, tok)
	if err != nil {
		return ""
	}
	return "\x1b[48;2;" + itoa(int(c.R)) + ";" + itoa(int(c.G)) + ";" + itoa(int(c.B)) + "m"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

// tabMark is the Unread_Mark drawn before a tab number: a dot in the primary
// token for activity, "!" in the error token for an error, "" for none. The
// shapes differ so the kinds stay apart without color.
func tabMark(st store.State, id string) string {
	switch st.TabNav.Kind(id) {
	case store.UnreadActivity:
		return PaintIn(st.Theme.Colors, "primary", "●")
	case store.UnreadError:
		return PaintIn(st.Theme.Colors, "error", "!")
	}
	return ""
}

// unreadStep runs the next (dir > 0) or previous (dir < 0) unread tab command.
func unreadStep(m *Model, env Env, dir int) Outcome {
	id, ok := store.NextUnread(m.st.TabNav, m.tabs.Items, m.tabs.Active, dir)
	if !ok {
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: "No unread tabs", At: env.Now.UnixMilli()}}}
	}
	return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}}}}
}

// syncGalleryHidden shows the Component gallery in the palette only while
// tui.gallery is true (Requirement 21.5).
func syncGalleryHidden(m *Model) {
	keys.SetHidden(keys.ActRouteGallery, !m.st.Prefs.Bool(prefs.KeyGallery))
}

// syncPaletteState tells the Command_Palette which rows apply: the tab rows
// while tabs show, and the Suggested rows by session and provider state.
func syncPaletteState(m *Model) {
	keys.SetPaletteState(keys.PaletteState{
		TabsOn:      tabsEnough(m.st.Prefs, len(m.tabs.Items)),
		HasSessions: len(m.st.SessionList) > 0,
		InSession:   m.st.Route.Kind == store.RouteSession,
		NoProvider:  m.st.Setup.Known && !m.st.Setup.HasProvider,
	})
}
