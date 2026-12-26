package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// SideRailWidth is the width of the Session_Tab rail of tui.tabs_position
// side, including its right border (Requirement 21.11).
const SideRailWidth = 22

// minSideBody is the least width the Session_View keeps beside the rail.
const minSideBody = 20

// tabsPosition returns the configured strip position; anything but bottom and
// side is top, the default.
func tabsPosition(p prefs.Prefs) string {
	switch v := p.String(prefs.KeyTabsPosition); v {
	case prefs.TabsBottom, prefs.TabsSide:
		return v
	}
	return prefs.TabsTop
}

func tabsHere(st store.State) bool {
	return st.Route.Kind == store.RouteSession && tabsEnough(st.Prefs, len(st.TabNav.Items))
}

func tabsOf(st store.State) Tabs {
	return Tabs{Items: st.TabNav.Items, Active: st.TabNav.Active}
}

// SideRail draws the rail of the Session_Tabs: one numbered tab per row, the
// active one marked with ">", Unread_Marks before the number, a border at the
// right edge. It is w cells wide and h rows tall.
func SideRail(st store.State, w, h int) []string {
	rows := make([]string, h)
	if w < 2 {
		return rows
	}
	t := scopedTabs(tabsOf(st), st)
	first := 0
	if t.Active >= h { // scroll so the active tab stays visible
		first = t.Active - h + 1
	}
	border := PaintIn(st.Theme.Colors, "text-weak", "│")
	for y := range rows {
		i := first + y
		line := ""
		if i < len(t.Items) {
			lead := " "
			label := tabHead(st, t.Items[i], i) + " " +
				strings.ReplaceAll(tabLabel(st, t.Items[i]), "\n", " ")
			if i == t.Active {
				lead = ">"
				label = PaintIn(st.Theme.Colors, "primary", render.Truncate(label, w-3))
			} else {
				label = render.Truncate(label, w-3)
			}
			line = lead + label
		}
		rows[y] = padTo(line, w-1) + border
	}
	return rows
}

func init() {
	AddStrip(StripBottom, "tabs.bottom", 0, Strip{
		Size: func(env Env, w, h int) int {
			if tabsPosition(env.State.Prefs) == prefs.TabsBottom && tabsHere(env.State) && h > 2 {
				return 1
			}
			return 0
		},
		Render: func(env Env, w, h int) []string {
			return []string{TabStrip(tabsOf(env.State), env.State, w)}
		},
	})
	AddStrip(StripSide, "tabs.side", 0, Strip{
		Size: func(env Env, w, h int) int {
			if tabsPosition(env.State.Prefs) == prefs.TabsSide && tabsHere(env.State) && w >= SideRailWidth+minSideBody {
				return SideRailWidth
			}
			return 0
		},
		Render: func(env Env, w, h int) []string { return SideRail(env.State, w, h) },
	})
}

// tabsAtTop reports whether the Session_Tab strip is drawn by the Session_View
// itself, above the view (the default position).
func (m *Model) tabsAtTop() bool { return tabsPosition(m.st.Prefs) == prefs.TabsTop }
