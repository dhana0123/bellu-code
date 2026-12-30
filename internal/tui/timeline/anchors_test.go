package timeline

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

func anchorFixture() []*store.MessageState {
	return []*store.MessageState{
		msg("m1", "user", "", part("p1", "text", `{"text":"hi"}`)),
		msg("m2", "assistant", "t1",
			part("p2", "tool", `{"tool":"read","status":"completed"}`),
			part("p3", "tool", `{"tool":"grep","status":"error"}`),
			part("p4", "text", `{"text":"done"}`)),
		msg("m3", "user", "", part("p5", "text", `{"text":"again"}`)),
		msg("m4", "assistant", "t2", part("p6", "text", `{"text":"ok"}`)),
	}
}

func TestAnchorIDAndSplit(t *testing.T) {
	if AnchorID("m1", "p1") != "m1/p1" || AnchorID("m1", "") != "m1/message" {
		t.Fatal("anchor id")
	}
	if m, p, ok := SplitAnchor("m1/p1"); !ok || m != "m1" || p != "p1" {
		t.Fatalf("split %q %q %v", m, p, ok)
	}
	for _, bad := range []string{"", "m1", "/p", "m/"} {
		if _, _, ok := SplitAnchor(bad); ok {
			t.Errorf("%q split", bad)
		}
	}
}

func TestEveryRowHasMessagePartAnchor(t *testing.T) {
	rows := BuildRows(anchorFixture(), RowOpts{Grouping: GroupAuto})
	for _, r := range rows {
		a := RowAnchor(r)
		if m, p, ok := SplitAnchor(a); !ok || m != r.MessageID || p == "" {
			t.Errorf("row %s has anchor %q", r.ID, a)
		}
	}
}

func TestFindAnchorInsideGroupAndMessageAlias(t *testing.T) {
	rows := BuildRows(anchorFixture(), RowOpts{Grouping: GroupAuto})
	// read and grep merge into one group row; p3 is only inside it.
	i, ok := FindAnchor(rows, "m2/p3")
	if !ok || rows[i].Kind != RowToolGroup {
		t.Fatalf("p3: %d %v %+v", i, ok, kinds(rows))
	}
	if j, ok := FindAnchor(rows, "m3/message"); !ok || rows[j].MessageID != "m3" {
		t.Fatalf("alias: %d %v", j, ok)
	}
	if _, ok := FindAnchor(rows, "m9/p1"); ok {
		t.Fatal("found a missing anchor")
	}
}

func TestExpandForAnchorOpensGroup(t *testing.T) {
	rows := BuildRows(anchorFixture(), RowOpts{Grouping: GroupAuto})
	st := DefaultExpand()
	got := ExpandForAnchor(st, rows, "m2/p3")
	i, _ := FindAnchor(rows, "m2/p3")
	if !IsExpanded(got, rows[i]) {
		t.Fatal("group not expanded")
	}
	if len(st.Rows) != 0 {
		t.Fatal("input state changed")
	}
	// A leaf row needs no expansion.
	u, _ := FindAnchor(rows, "m1/p1")
	if g := ExpandForAnchor(st, rows, "m1/p1"); IsExpanded(g, rows[u]) || len(g.Rows) != 0 {
		t.Fatal("leaf expanded")
	}
	// An activity row and its inner group open together.
	low := BuildRows(anchorFixture(), RowOpts{Grouping: GroupAuto, Verbosity: VerbosityLow})
	k, ok := FindAnchor(low, "m2/p3")
	if !ok || low[k].Kind != RowActivity {
		t.Fatalf("activity: %v %v", ok, kinds(low))
	}
	g := ExpandForAnchor(st, low, "m2/p3")
	if !IsExpanded(g, low[k]) || !IsExpanded(g, low[k].Children[0]) {
		t.Fatalf("activity not expanded: %+v", g.Rows)
	}
}

func TestLastUserErrorAndRequestAnchors(t *testing.T) {
	rows := BuildRows(anchorFixture(), RowOpts{Grouping: GroupAuto})
	if i, ok := LastUserRow(rows); !ok || rows[i].ID != "m3/p5" {
		t.Fatalf("last user %d %v", i, ok)
	}
	if _, ok := LastUserRow(BuildRows(anchorFixture()[3:], RowOpts{})); ok {
		t.Fatal("user row without a user message")
	}
	if a, ok := LastErrorAnchor(rows); !ok || a != "m2/p3" {
		t.Fatalf("error anchor %q %v", a, ok)
	}
	if _, ok := LastErrorAnchor(BuildRows(anchorFixture()[:1], RowOpts{})); ok {
		t.Fatal("error anchor without error")
	}
	ms := anchorFixture()
	ms[1].Parts[0].Part.CallID = "c1"
	rows = BuildRows(ms, RowOpts{Grouping: GroupAuto})
	if a, ok := RequestAnchor(rows, "c1"); !ok || a != "m2/p2" {
		t.Fatalf("request anchor %q %v", a, ok)
	}
	if _, ok := RequestAnchor(rows, ""); ok {
		t.Fatal("empty call id")
	}
}

func layoutOf(rows []Row, hs []int) *Layout {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return NewLayout(ids, hs)
}

func TestGoToMissingAnchorLeavesState(t *testing.T) {
	rows := BuildRows(anchorFixture(), RowOpts{})
	l := layoutOf(rows, []int{3, 2, 2, 2, 2, 2, 2})
	sc := l.StateAt(2, 5, store.ScrollState{Pinned: true})
	exp, got, ok := GoTo(l, rows, DefaultExpand(), sc, "zz/nope", 5)
	if ok || got != sc || len(exp.Rows) != 0 {
		t.Fatalf("moved: %v %+v", ok, got)
	}
}

// anchorsOf lists the Anchor of every row and of every row nested in a group.
func anchorsOf(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, RowAnchor(r))
		out = append(out, anchorsOf(r.Children)...)
	}
	return out
}

// Feature: bellu-code-tui, Property 73: Going to an Anchor shows it first
// **Validates: Requirements 21.81, 21.83**
func TestPropGoToAnchorShowsRowFirst(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 10).Draw(t, "messages")
		var ms []*store.MessageState
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("m%d", i)
			if rapid.Bool().Draw(t, "user") {
				ms = append(ms, msg(id, "user", "", part(id+"u", "text", `{"text":"q"}`)))
				continue
			}
			var ps []store.PartState
			for j, k := 0, rapid.IntRange(1, 4).Draw(t, "parts"); j < k; j++ {
				pid := fmt.Sprintf("%sp%d", id, j)
				switch rapid.IntRange(0, 2).Draw(t, "kind") {
				case 0:
					ps = append(ps, part(pid, "text", `{"text":"a"}`))
				case 1:
					ps = append(ps, part(pid, "tool", `{"tool":"read","status":"completed"}`))
				default:
					ps = append(ps, part(pid, "tool", `{"tool":"grep","status":"error"}`))
				}
			}
			ms = append(ms, msg(id, "assistant", "t"+id, ps...))
		}
		opts := RowOpts{Grouping: GroupAuto}
		if rapid.Bool().Draw(t, "low") {
			opts.Verbosity = VerbosityLow
		}
		rows := BuildRows(ms, opts)
		if len(rows) == 0 {
			t.Skip()
		}
		hs := make([]int, len(rows))
		for i := range hs {
			hs[i] = rapid.IntRange(1, 6).Draw(t, "height")
		}
		l := layoutOf(rows, hs)
		vp := rapid.IntRange(1, 15).Draw(t, "viewport")
		limit := max(l.Total()-vp, 0)
		start := store.ScrollState{Pinned: rapid.Bool().Draw(t, "pinned")}
		if !start.Pinned {
			start = l.StateAt(rapid.IntRange(0, limit).Draw(t, "start"), vp, start)
		}
		for _, a := range anchorsOf(rows) {
			i, ok := FindAnchor(rows, a)
			if !ok {
				t.Fatalf("anchor %q of a row not found", a)
			}
			_, sc, ok := GoTo(l, rows, DefaultExpand(), start, a, vp)
			if !ok {
				t.Fatalf("GoTo %q failed", a)
			}
			top, _ := l.Top(rows[i].ID)
			got := l.Offset(sc, vp)
			if got != min(top, limit) || got < 0 || got > limit {
				t.Fatalf("anchor %q: offset %d, want %d (top %d limit %d)", a, got, min(top, limit), top, limit)
			}
		}
		// An Anchor that is not in the rows leaves the offset alone.
		_, same, ok := GoTo(l, rows, DefaultExpand(), start, "absent/none", vp)
		if ok || same != start || l.Offset(same, vp) != l.Offset(start, vp) {
			t.Fatal("missing anchor moved the Timeline")
		}
		// Jump to the last user message: the last user row, or no change.
		i, ok := LastUserRow(rows)
		hasUser := false
		for _, r := range rows {
			hasUser = hasUser || r.Kind == RowUser
		}
		if ok != hasUser {
			t.Fatalf("LastUserRow ok=%v, user rows present=%v", ok, hasUser)
		}
		if ok {
			for _, r := range rows[i+1:] {
				if r.Kind == RowUser {
					t.Fatalf("row %s is a later user row than %s", r.ID, rows[i].ID)
				}
			}
			_, sc, found := GoTo(l, rows, DefaultExpand(), start, RowAnchor(rows[i]), vp)
			top, _ := l.Top(rows[i].ID)
			if !found || l.Offset(sc, vp) != min(top, limit) {
				t.Fatalf("jump to last user row: offset %d, want %d", l.Offset(sc, vp), min(top, limit))
			}
		}
	})
}

// Feature: bellu-code-tui, Property 74: Markdown source mode shows the source
// **Validates: Requirements 21.85, 21.86**
func TestPropSourceModeShowsSource(t *testing.T) {
	p := mdProfile(t)
	termtest.Check(t, func(t *rapid.T) {
		text := rapid.StringMatching("[a-zA-Z0-9 #*`_>\\n-]{0,80}").Draw(t, "text")
		width := rapid.IntRange(1, 40).Draw(t, "width")
		muted := rapid.Bool().Draw(t, "muted")
		strip := func(s string) string { return strings.Join(strings.Fields(s), "") }
		// tui.markdown_source on.
		lines := RenderText(text, width, p, true, muted)
		joined := strings.Join(lines, "\n")
		if got := strip(joined); got != strip(text) {
			t.Fatalf("source %q shown as %q", text, got)
		}
		if strings.Contains(joined, "\x1b[") {
			t.Fatalf("source mode styled %q", text)
		}
		// Toggling the setting twice returns the original display.
		_ = RenderText(text, width, p, false, muted)
		if again := RenderText(text, width, p, true, muted); strings.Join(again, "\n") != joined {
			t.Fatalf("display changed after toggling twice: %q vs %q", again, lines)
		}
	})
}

var sgrColorRe = regexp.MustCompile(`38;2;\d+;\d+;\d+`)

func sgrColors(s string) []string { return sgrColorRe.FindAllString(s, -1) }

func TestRenderMutedUsesOneColor(t *testing.T) {
	p := mdProfile(t)
	src := "# Head\n\nsome **bold** and `code`\n\n```go\nfunc main() {}\n```\n"
	out := strings.Join(RenderMuted(src, 60, p), "\n")
	plain := strings.Join(RenderMarkdown(src, 60, p), "\n")
	weak, _ := p.Theme.Color(p.Mode, MutedToken)
	want := fmt.Sprintf("38;2;%d;%d;%d", weak.R, weak.G, weak.B)
	for _, seq := range sgrColors(out) {
		if seq != want {
			t.Errorf("color %s in muted output, want only %s", seq, want)
		}
	}
	if len(sgrColors(plain)) < 2 || out == plain {
		t.Error("the normal render is expected to use several colors")
	}
	if !strings.Contains(out, "\x1b[1;") && !strings.Contains(out, "\x1b[1m") {
		t.Error("bold lost in the muted render")
	}
	if toggled := RenderText(src, 60, p, true, true); strings.Contains(strings.Join(toggled, "\n"), "\x1b[") {
		t.Error("source mode styled the text")
	}
}
