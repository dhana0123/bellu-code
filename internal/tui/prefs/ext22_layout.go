package prefs

import "time"

// Sidebar width limits of the Pane_Handle (Requirements 22.47 to 22.49).
const (
	// SidebarDefaultWidth is the width the sidebar returns to on a double press.
	SidebarDefaultWidth = 32
	// SidebarMinWidth is the narrowest the sidebar can be dragged.
	SidebarMinWidth = 24
	// SidebarMaxWidth is the widest the sidebar can be dragged.
	SidebarMaxWidth = 60
	// SidebarMainMin is the number of columns kept for the main area: the
	// sidebar is at most the terminal width minus this.
	SidebarMainMin = 44
	// SidebarDoublePress is the longest time between the two presses that reset
	// the width.
	SidebarDoublePress = 300 * time.Millisecond
)

// SidebarBounds returns the least and the greatest sidebar width for a terminal
// total cells wide: 24 and the smaller of 60 and total minus 44. The greatest
// is never below the least.
func SidebarBounds(total int) (lo, hi int) {
	lo = SidebarMinWidth
	hi = min(SidebarMaxWidth, total-SidebarMainMin)
	return lo, max(hi, lo)
}

// ClampSidebar limits width to SidebarBounds(total).
func ClampSidebar(width, total int) int {
	lo, hi := SidebarBounds(total)
	return min(max(width, lo), hi)
}
