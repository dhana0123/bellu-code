package dialogs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func entries(prefix string, n int) []SearchEntry {
	out := make([]SearchEntry, n)
	for i := range out {
		out[i] = SearchEntry{ID: fmt.Sprintf("%s%d", prefix, i), Title: fmt.Sprintf("%s item %d", prefix, i)}
	}
	return out
}

func TestSearchGroupsAndCaps(t *testing.T) {
	s := NewSearch(SearchSource{
		Sessions:     entries("sess", 120),
		Commands:     entries("cmd", 3),
		Destinations: []SearchEntry{{ID: "home", Title: "Home"}},
		Files: func(q string) ([]SearchEntry, error) {
			return entries("file", 80), nil
		},
	})
	typeStr(s, "i")
	if n := len(s.Results(GroupSessions)); n != MaxPerGroup {
		t.Fatalf("sessions=%d", n)
	}
	if n := len(s.Results(GroupFiles)); n != MaxPerGroup {
		t.Fatalf("files=%d", n)
	}
	out := strings.Join(s.Render(60, 12), "\n")
	if !strings.Contains(out, "Sessions (50)") {
		t.Fatalf("group header missing:\n%s", out)
	}
}

func TestSearchNoResultsMessage(t *testing.T) {
	s := NewSearch(SearchSource{Sessions: entries("a", 3), Destinations: []SearchEntry{{ID: "home", Title: "Home"}}})
	typeStr(s, "zzz")
	if !s.Empty() || !strings.Contains(strings.Join(s.Render(50, 8), "\n"), "No results for \"zzz\"") {
		t.Fatalf("no-results message missing:\n%s", strings.Join(s.Render(50, 8), "\n"))
	}
}

func TestSearchChooseAndFileFailureRetry(t *testing.T) {
	fail := true
	s := NewSearch(SearchSource{
		Destinations: []SearchEntry{{ID: "projects", Title: "Projects"}},
		Files: func(string) ([]SearchEntry, error) {
			if fail {
				return nil, fmt.Errorf("%w: down", ErrCoreUnreachable)
			}
			return []SearchEntry{{ID: "p/a.go", Title: "p/a.go"}}, nil
		},
	})
	typeStr(s, "p")
	if !strings.Contains(s.GroupError(GroupFiles), "unreachable") {
		t.Fatalf("file error missing: %q", s.GroupError(GroupFiles))
	}
	if !strings.Contains(strings.Join(s.Render(70, 10), "\n"), "Files search failed") {
		t.Fatal("error row not drawn")
	}
	fail = false
	s.Key(k("ctrl+r"))
	if s.GroupError(GroupFiles) != "" || len(s.Results(GroupFiles)) != 1 {
		t.Fatal("retry did not reload")
	}
	r := s.Key(k("enter")) // first selectable row is the file
	c, _ := r.Value.(SearchChoice)
	if !r.Accepted || c.Group != GroupFiles || c.ID != "p/a.go" {
		t.Fatalf("%+v", r)
	}
}

func TestSearchCommandLoadFailureAndRetry(t *testing.T) {
	calls := 0
	s := NewSearch(SearchSource{LoadCommands: func() ([]SearchEntry, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("nope")
		}
		return []SearchEntry{{ID: "init", Title: "/init"}}, nil
	}})
	if s.GroupError(GroupCommands) == "" {
		t.Fatal("error missing")
	}
	s.Key(k("ctrl+r"))
	if s.GroupError(GroupCommands) != "" || len(s.Results(GroupCommands)) != 1 {
		t.Fatal("retry failed")
	}
}

func TestSearchUpdatesWithin200msFor1000Sessions(t *testing.T) {
	s := NewSearch(SearchSource{Sessions: entries("session", 1000), Commands: entries("cmd", 500)})
	start := time.Now()
	for _, r := range "session 99" {
		s.Key(typed(string(r)))
		s.Render(80, 30)
	}
	if d := time.Since(start) / 10; d > 200*time.Millisecond {
		t.Fatalf("keystroke took %v", d)
	}
}

// Feature: bellu-code-tui, Property 17: List filters return only matching entries, capped, with an empty state
// **Validates: Requirements 10.4**
func TestPropSearchMatchesCapsAndEmpty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		word := rapid.StringMatching(`[a-c]{1,4}`)
		mk := func(label string) []SearchEntry {
			titles := rapid.SliceOfN(word, 0, 120).Draw(t, label)
			out := make([]SearchEntry, len(titles))
			for i, ti := range titles {
				out[i] = SearchEntry{ID: fmt.Sprint(i), Title: ti}
			}
			return out
		}
		src := SearchSource{Sessions: mk("sessions"), Commands: mk("commands"), Destinations: mk("dest")}
		q := rapid.StringMatching(`[a-c]{0,3}`).Draw(t, "query")
		s := NewSearch(src)
		typeStr(s, q)
		total := 0
		for g, all := range map[SearchGroup][]SearchEntry{GroupSessions: src.Sessions, GroupCommands: src.Commands, GroupDestinations: src.Destinations} {
			got := s.Results(g)
			if len(got) > MaxPerGroup {
				t.Fatalf("%s has %d results", g, len(got))
			}
			want := 0
			for _, e := range all {
				if strings.Contains(e.Title, q) {
					want++
				}
			}
			if want > MaxPerGroup {
				want = MaxPerGroup
			}
			if len(got) != want {
				t.Fatalf("%s: got %d want %d for %q", g, len(got), want, q)
			}
			for _, e := range got {
				if !strings.Contains(strings.ToLower(e.Title), q) {
					t.Fatalf("%q does not match %q", e.Title, q)
				}
			}
			total += len(got)
		}
		if s.Empty() != (total == 0) {
			t.Fatalf("Empty()=%v with %d results", s.Empty(), total)
		}
	})
}
