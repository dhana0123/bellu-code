package statefiles

// Layout is the content of layout.json in the TUI data directory: what the
// user arranged by hand (Requirement 22.48).
type Layout struct {
	// SidebarWidth is the width the user dragged the sidebar to; 0 means the
	// default width.
	SidebarWidth int `json:"sidebar_width,omitempty"`
}

// LoadLayout reads layout.json. A missing or unreadable file gives the zero
// Layout (the store shows its notice for an unreadable one).
func (s *Store) LoadLayout() Layout {
	var l Layout
	if !s.Named("layout").Load(&l) || l.SidebarWidth < 0 {
		return Layout{}
	}
	return l
}

// SaveLayout writes layout.json atomically. A directory that cannot be written
// leaves the value in memory for this run.
func (s *Store) SaveLayout(l Layout) {
	if l.SidebarWidth < 0 {
		l.SidebarWidth = 0
	}
	_ = s.Named("layout").Save(l)
}
