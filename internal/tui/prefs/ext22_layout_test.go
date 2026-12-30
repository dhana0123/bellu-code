package prefs

import "testing"

func TestSidebarBoundsFollowTheTerminalWidth(t *testing.T) {
	cases := []struct{ total, lo, hi int }{
		{100, 24, 56}, {104, 24, 60}, {200, 24, 60}, {60, 24, 24}, {0, 24, 24},
	}
	for _, c := range cases {
		lo, hi := SidebarBounds(c.total)
		if lo != c.lo || hi != c.hi {
			t.Errorf("SidebarBounds(%d) = %d,%d, want %d,%d", c.total, lo, hi, c.lo, c.hi)
		}
	}
	if ClampSidebar(5, 120) != 24 || ClampSidebar(500, 120) != 60 || ClampSidebar(40, 120) != 40 {
		t.Fatal("ClampSidebar")
	}
	if SidebarDefaultWidth < SidebarMinWidth || SidebarDefaultWidth > SidebarMaxWidth {
		t.Fatal("the default must lie in range")
	}
}
