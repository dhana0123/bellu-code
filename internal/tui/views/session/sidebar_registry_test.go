package session

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/app"
)

func TestAddSidebarSectionOrderAndPanics(t *testing.T) {
	sidebarSections.mu.Lock()
	saved := sidebarSections.list
	sidebarSections.list = nil
	sidebarSections.mu.Unlock()
	t.Cleanup(func() { sidebarSections.mu.Lock(); sidebarSections.list = saved; sidebarSections.mu.Unlock() })

	if got := extraSidebarLines(app.Env{}, "s1", 20); got != nil {
		t.Fatalf("no section must add nothing, got %v", got)
	}
	mk := func(title string) SidebarSection {
		return func(_ app.Env, id string, _ int) []string { return []string{title, "  " + id} }
	}
	AddSidebarSection("b", 1, mk("B"))
	AddSidebarSection("a", 1, mk("A"))
	AddSidebarSection("first", 0, mk("F"))
	AddSidebarSection("empty", 9, func(app.Env, string, int) []string { return nil })
	got := strings.Join(extraSidebarLines(app.Env{}, "s1", 20), "|")
	if got != "|F|  s1||A|  s1||B|  s1" {
		t.Fatalf("lines %q", got)
	}
	for name, f := range map[string]func(){
		"dup": func() { AddSidebarSection("a", 0, mk("x")) }, "nil": func() { AddSidebarSection("n", 0, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected a panic", name)
				}
			}()
			f()
		}()
	}
}
