package session

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func TestDockColumnsMatchTheRoot(t *testing.T) {
	if app.SidebarDockCols != SidebarMinCols {
		t.Fatalf("app.SidebarDockCols = %d, SidebarMinCols = %d", app.SidebarDockCols, SidebarMinCols)
	}
}

// Feature: bellu-code-tui, Property 92: The Path_Menu lists only the actions that can run
// **Validates: Requirements 22.59, 22.61, 22.62**
func TestShortenPathPropFitsAndKeepsHome(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		seg := rapid.StringMatching(`[a-z0-9é世]{1,12}`)
		home := "/home/" + seg.Draw(t, "user")
		var rest []string
		for i := 0; i < rapid.IntRange(0, 6).Draw(t, "n"); i++ {
			rest = append(rest, seg.Draw(t, "seg"))
		}
		below := rapid.Bool().Draw(t, "below")
		path := "/srv/" + strings.Join(rest, "/")
		if below {
			path = strings.Join(append([]string{home}, rest...), "/")
		}
		w := rapid.IntRange(1, 80).Draw(t, "w")
		got := ShortenPath(path, home, w)
		if render.Width(got) > w {
			t.Fatalf("%q is %d wide, limit %d", got, render.Width(got), w)
		}
		cut := strings.HasPrefix(got, render.Ellipsis)
		if !cut && below != strings.HasPrefix(got, "~") {
			t.Fatalf("path %q home %q gave %q (below=%v)", path, home, got, below)
		}
		if cut && !strings.HasSuffix(path, strings.TrimPrefix(got, render.Ellipsis)) && !strings.HasSuffix(strings.Replace(path, home, "~", 1), strings.TrimPrefix(got, render.Ellipsis)) {
			t.Fatalf("%q is not the tail of %q", got, path)
		}
	})
}

func TestShortenPathExamples(t *testing.T) {
	cases := []struct {
		path, home string
		w          int
		want       string
	}{
		{"/home/u/proj", "/home/u", 20, "~/proj"},
		{"/home/u", "/home/u", 20, "~"},
		{"/home/user2/proj", "/home/u", 40, "/home/user2/proj"},
		{"/home/u/some/deep/project", "/home/u", 12, "…eep/project"},
		{"/srv/app", "", 3, "…pp"},
		{"/srv/app", "/home/u", 0, ""},
	}
	for _, c := range cases {
		if got := ShortenPath(c.path, c.home, c.w); got != c.want {
			t.Errorf("ShortenPath(%q,%q,%d) = %q, want %q", c.path, c.home, c.w, got, c.want)
		}
	}
}

// Feature: bellu-code-tui, Property 99: The sidebar footer fits the sidebar
// **Validates: Requirements 22.59, 22.60**
func TestFooterLinesPropFitTheSidebar(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		dir := "/home/u/" + rapid.StringMatching(`[a-z/世]{0,50}`).Draw(t, "dir")
		branch := rapid.StringMatching(`[a-z/-]{0,20}`).Draw(t, "branch")
		version := rapid.SampledFrom([]string{"", "1.2.3", "v2.0", "dev-build"}).Draw(t, "version")
		w := rapid.IntRange(8, 70).Draw(t, "w")
		rows := rapid.IntRange(1, 2).Draw(t, "rows")
		lines := FooterLines(dir, "/home/u", branch, version, w, rows)
		if len(lines) != rows {
			t.Fatalf("got %d lines, want %d", len(lines), rows)
		}
		for _, l := range lines {
			if render.Width(l) > w {
				t.Fatalf("%q is %d wide, limit %d", l, render.Width(l), w)
			}
		}
		if branch != "" && render.Width(":"+branch) <= w-1 && !strings.HasSuffix(lines[0], ":"+branch) {
			t.Fatalf("branch lost in %q (width %d)", lines[0], w)
		}
		if rows == 2 {
			want := footerVersion(version)
			if version == "" && want != "dev" {
				t.Fatalf("empty version = %q", want)
			}
			if render.Truncate(want, w) != lines[1] {
				t.Fatalf("version line %q, want %q", lines[1], want)
			}
		}
	})
}

func TestFooterLinesExamples(t *testing.T) {
	got := FooterLines("/home/u/proj", "/home/u", "feat/x", "1.4.0", 32, 2)
	if len(got) != 2 || got[0] != "~/proj:feat/x" || got[1] != "v1.4.0" {
		t.Fatalf("%q", got)
	}
	if got := FooterLines("/home/u/proj", "/home/u", "", "", 32, 2); got[1] != "dev" || got[0] != "~/proj" {
		t.Fatalf("%q", got)
	}
	if got := FooterLines("/a", "", "", "1", 10, 0); got != nil {
		t.Fatalf("%q", got)
	}
}

func TestSidebarFooterShrinksToDirectoryRowOnShortTerminals(t *testing.T) {
	r := newRig(t, 120, 30)
	env := app.Env{State: r.h.Model().State()}
	tall := sidebarFooterRows(r.v, env, "s1", 32, 30)
	if len(tall) != 2 || !strings.Contains(stripSGR(tall[0]), "/home/u/proj") {
		t.Fatalf("tall = %q", tall)
	}
	if !strings.Contains(stripSGR(tall[1]), "dev") {
		t.Fatalf("version row = %q", tall[1])
	}
	for _, h := range []int{13, 10, 5} {
		if short := sidebarFooterRows(r.v, env, "s1", 32, h); len(short) != 1 {
			t.Fatalf("h=%d: %q, want the directory row only", h, short)
		}
	}
	if two := sidebarFooterRows(r.v, env, "s1", 32, 14); len(two) != 2 {
		t.Fatalf("h=14 leaves 12 rows for the sections: %q", two)
	}
}

func TestSidebarFooterIsPinnedInTheFrame(t *testing.T) {
	r := newRig(t, 120, 30)
	r.leader('b')
	lines := strings.Split(r.screen(), "\n")
	found := false
	for i, l := range lines {
		if strings.Contains(l, "/home/u/proj") && i >= len(lines)-4 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the directory row is not in the last rows:\n%s", r.screen())
	}
}

func stripSGR(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestFooterBranchComesFromTheWorktreeList(t *testing.T) {
	ft.mu.Lock()
	ft.worktrees["pw"] = []api.Worktree{{Directory: "/w/feat/", Branch: "feat"}, {Directory: "/w/main", Branch: "main"}}
	ft.mu.Unlock()
	t.Cleanup(func() { ft.mu.Lock(); delete(ft.worktrees, "pw"); ft.mu.Unlock() })
	if got := footerBranch("pw", "/w/feat"); got != "feat" {
		t.Fatalf("branch = %q", got)
	}
	if footerBranch("pw", "/elsewhere") != "" || footerBranch("other", "/w/feat") != "" || footerBranch("pw", "") != "" {
		t.Fatal("a directory the list does not hold has no branch")
	}
}

func TestFooterFetchesOncePerDirectoryAndRetriesMissesLater(t *testing.T) {
	now := time.Unix(5000, 0)
	key := "pf"
	t.Cleanup(func() {
		ft.mu.Lock()
		delete(ft.inflight, key)
		delete(ft.tried, key+"\x00/d")
		delete(ft.worktrees, key)
		ft.mu.Unlock()
	})
	if !footerNeedsFetch(key, "/d", now) {
		t.Fatal("first sight of a directory must fetch")
	}
	if footerNeedsFetch(key, "/d", now.Add(time.Minute)) {
		t.Fatal("one request at a time")
	}
	ft.mu.Lock()
	delete(ft.inflight, key)
	ft.mu.Unlock()
	if footerNeedsFetch(key, "/d", now.Add(footerRefresh/2)) {
		t.Fatal("too soon to retry a miss")
	}
	if !footerNeedsFetch(key, "/d", now.Add(footerRefresh+time.Second)) {
		t.Fatal("a miss is retried after the refresh time")
	}
}

func TestFooterWorktreeMessageFillsTheCache(t *testing.T) {
	const key = "pm"
	t.Cleanup(func() { ft.mu.Lock(); delete(ft.worktrees, key); delete(ft.inflight, key); ft.mu.Unlock() })
	ft.mu.Lock()
	ft.inflight[key] = true
	ft.mu.Unlock()
	r := newRig(t, 120, 30)
	r.h.Send(footerWorktrees{Project: key, List: []api.Worktree{{Directory: "/x", Branch: "b1"}}})
	if footerBranch(key, "/x") != "b1" {
		t.Fatal("the result did not reach the cache")
	}
	ft.mu.Lock()
	still := ft.inflight[key]
	ft.mu.Unlock()
	if still {
		t.Fatal("the request is over")
	}
}

func TestClickOnFooterDirectoryRowOpensPathMenu(t *testing.T) {
	r := newRig(t, 120, 30)
	r.leader('b')
	_ = r.screen() // draws, which records the footer geometry
	ft.mu.Lock()
	g := ft.geo
	ft.mu.Unlock()
	if g.dir != "/home/u/proj" {
		t.Fatalf("geo = %+v", g)
	}
	ox, oy := r.h.Model().RouteOrigin()
	rows := r.v.sidebarFooter(app.Env{State: r.h.Model().State()}, "s1", g.w, g.h)
	y := oy + g.h - len(rows)
	r.h.Send(tea.MouseClickMsg{X: ox + 2, Y: y - 1, Button: tea.MouseLeft}) // a row above: no menu
	if d := r.h.Model().State().Dialogs; len(d) != 0 {
		t.Fatalf("dialogs = %v", d)
	}
	r.h.Send(tea.MouseClickMsg{X: ox + 2, Y: y, Button: tea.MouseLeft})
	st := r.h.Model().State()
	if len(st.Dialogs) == 0 || st.Dialogs[len(st.Dialogs)-1].Kind != "path_menu" || st.Dialogs[len(st.Dialogs)-1].Args["path"] != "/home/u/proj" {
		t.Fatalf("dialogs = %+v", st.Dialogs)
	}
}

func TestSidebarEdgeIsTheHandleInTheBelluTokens(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	env := app.Env{State: store.State{Theme: store.ThemeState{Mode: "dark", Colors: th}}}
	app.SetSidebarWidth(0)
	got := sidebarHandle(env)
	if stripSGR(got) != "┃" {
		t.Fatalf("edge = %q", got)
	}
	weak, _ := th.Color(theme.Dark, "border-weak-base")
	if !strings.Contains(got, ";"+itoa(int(weak.G))+";") {
		t.Fatalf("edge %q lacks the border-weak-base color %v", got, weak)
	}
}
