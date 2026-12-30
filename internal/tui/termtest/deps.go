package termtest

// Blank imports keep the TUI dependencies pinned in go.mod until the packages that use them land.
import (
	_ "charm.land/bubbletea/v2"
	_ "charm.land/lipgloss/v2"
	_ "github.com/alecthomas/chroma/v2"
	_ "github.com/charmbracelet/x/ansi"
	_ "github.com/rivo/uniseg"
	_ "github.com/yuin/goldmark"
)
