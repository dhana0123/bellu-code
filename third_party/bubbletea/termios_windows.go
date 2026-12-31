//go:build windows

package tea

import "github.com/charmbracelet/x/term"

// Bellu Code patch (third_party/bubbletea/BELLU_PATCH.md): Windows consoles
// do not keep tab stops and backspace motion reliable (the classic conhost of
// cmd.exe drew text in the wrong columns), so cursor moves use explicit
// cursor sequences instead of hard tabs and backspaces.
func (p *Program) checkOptimizedMovements(*term.State) {
	p.useHardTabs = false
	p.useBackspace = false
}
