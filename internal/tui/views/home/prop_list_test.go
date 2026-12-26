package home_test

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// hlSession is a generated session with the title the Home list should show.
type hlSession struct {
	info  wire.SessionInfo
	title string
	mark  string
}

var hlMarkRe = regexp.MustCompile(`zq\d{3}`)

func hlGen(t *rapid.T) []hlSession {
	n := rapid.IntRange(0, 25).Draw(t, "n")
	times := rapid.SliceOfNDistinct(rapid.IntRange(1, 100000), n, n, func(v int) int { return v }).Draw(t, "times")
	var out []hlSession
	for i := 0; i < n; i++ {
		mark := fmt.Sprintf("zq%03d", i)
		tail := rapid.StringMatching(`[a-z]{0,6}( [a-z]{1,12}){0,14}`).Draw(t, "tail")
		title := strings.Join(strings.Fields(mark+" "+tail), " ")
		info := wire.SessionInfo{
			ID: fmt.Sprintf("s%03d", i), ProjectID: "p1", Title: title,
			TimeUpdated: t0.Add(-time.Duration(times[i]) * time.Minute).UnixMilli(),
		}
		if rapid.IntRange(0, 4).Draw(t, "other") == 0 {
			info.ProjectID = "p2"
		}
		if rapid.IntRange(0, 4).Draw(t, "child") == 0 {
			info.ParentID = "s000"
		}
		out = append(out, hlSession{info: info, title: title, mark: mark})
	}
	return out
}

func hlPlainRows(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = sgr.ReplaceAllString(r, "")
	}
	return out
}

// Feature: bellu-code-tui, Property 8: Home session list is the ten most recent, in order, within width
//
// **Validates: Requirements 3.2, 3.5, 3.9**
func TestHLHomeListMostRecentInOrderWithinWidth(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		all := hlGen(rt)
		w := rapid.IntRange(60, 140).Draw(rt, "w")
		f := &fakeAPI{}
		var want []hlSession
		for _, s := range all {
			f.sessions = append(f.sessions, s.info)
			if s.info.ProjectID == "p1" && s.info.ParentID == "" {
				want = append(want, s)
			}
		}
		sort.SliceStable(want, func(i, j int) bool { return want[i].info.TimeUpdated > want[j].info.TimeUpdated })
		if len(want) > 10 {
			want = want[:10]
		}
		const ht = 50
		h, _ := rig(t, f, w, ht)
		rows := hlPlainRows(screen(h, w, ht))

		var got []string
		for _, r := range rows {
			if render.Width(r) > w {
				rt.Fatalf("row wider than %d: %q", w, r)
			}
			if m := hlMarkRe.FindString(r); m != "" {
				got = append(got, m)
				for _, s := range want {
					if s.mark != m {
						continue
					}
					whole := strings.Contains(r, s.title)
					if !whole && !strings.Contains(r, "…") {
						rt.Fatalf("title cut without ellipsis: %q", r)
					}
					if whole && strings.Contains(r, s.title+"…") && !strings.HasSuffix(s.title, "…") {
						rt.Fatalf("ellipsis on a title that fits: %q", r)
					}
					if render.Width(s.title) <= 17 && !whole {
						rt.Fatalf("short title truncated: %q", r)
					}
				}
			}
		}
		var wantMarks []string
		for _, s := range want {
			wantMarks = append(wantMarks, s.mark)
		}
		if strings.Join(got, ",") != strings.Join(wantMarks, ",") {
			rt.Fatalf("listed %v, want %v", got, wantMarks)
		}
	})
}

// Feature: bellu-code-tui, Property 8: selection never wraps and stays visible
//
// **Validates: Requirements 3.2, 3.5, 3.9**
func TestHLSelectionClampedAndVisible(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		all := hlGen(rt)
		w := rapid.IntRange(60, 140).Draw(rt, "w")
		ht := rapid.IntRange(16, 40).Draw(rt, "h")
		f := &fakeAPI{}
		var want []hlSession
		for _, s := range all {
			f.sessions = append(f.sessions, s.info)
			if s.info.ProjectID == "p1" && s.info.ParentID == "" {
				want = append(want, s)
			}
		}
		sort.SliceStable(want, func(i, j int) bool { return want[i].info.TimeUpdated > want[j].info.TimeUpdated })
		if len(want) > 10 {
			want = want[:10]
		}
		h, _ := rig(t, f, w, ht)
		sel := -1
		selRe := regexp.MustCompile(`> (zq\d{3})`)
		moves := rapid.SliceOfN(rapid.Bool(), 0, 30).Draw(rt, "moves")
		for _, down := range moves {
			if down {
				h.Send(press("down"))
				if len(want) > 0 && sel < len(want)-1 {
					sel++
				}
			} else {
				h.Send(press("up"))
				if sel > 0 {
					sel--
				}
			}
			if sel < 0 {
				continue
			}
			var found string
			for _, r := range hlPlainRows(screen(h, w, ht)) {
				if m := selRe.FindStringSubmatch(r); m != nil && strings.HasPrefix(strings.TrimSpace(r), ">") {
					found = m[1]
				}
			}
			if found != want[sel].mark {
				rt.Fatalf("selected %q (h=%d), want index %d = %q", found, ht, sel, want[sel].mark)
			}
		}
	})
}

// Feature: bellu-code-tui, Property 8: whitespace-only prompt creates no session
//
// **Validates: Requirements 3.2, 3.5, 3.9**
func TestHLWhitespacePromptCreatesNoSession(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		ws := rapid.SliceOfN(rapid.SampledFrom([]rune{' ', '\u00a0', '\u3000'}), 1, 12).Draw(rt, "ws")
		f := &fakeAPI{}
		h, _ := rig(t, f, 80, 24)
		typeText(h, string(ws))
		h.Send(press("enter"))
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.created != 0 || len(f.prompts) != 0 {
			rt.Fatalf("created=%d prompts=%v for %q", f.created, f.prompts, string(ws))
		}
	})
}
