package timeline

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func v22State(level string) *store.State {
	p := prefs.Default()
	ext := map[string]any{}
	for k, v := range p.Ext {
		ext[k] = v
	}
	ext[prefs.KeyVerbosity] = level
	p.Ext = ext
	return &store.State{Prefs: p}
}

func v22Messages() []*store.MessageState {
	return []*store.MessageState{
		msg("u1", "user", "", part("p0", "text", `{"text":"go"}`)),
		msg("a1", "assistant", "t1",
			part("p1", "reasoning", `{"text":"think"}`),
			part("p2", "tool", `{"tool":"bash","status":"completed"}`),
			part("p3", "tool", `{"tool":"bash","status":"completed"}`),
			part("p4", "tool", `{"tool":"edit","status":"completed"}`),
			part("p5", "tool", `{"tool":"read","status":"completed"}`),
			part("p6", "tool", `{"tool":"grep","status":"completed"}`),
			part("p7", "text", `{"text":"done"}`)),
	}
}

func TestVerbosityCycleReturnsToStart(t *testing.T) {
	for _, start := range []string{"low", "medium", "high"} {
		l := start
		for i := 0; i < 3; i++ {
			l = NextVerbosity(l)
		}
		if l != start {
			t.Fatalf("three steps from %s ended at %s", start, l)
		}
	}
	if NextVerbosity("low") != "medium" || NextVerbosity("medium") != "high" || NextVerbosity("high") != "low" {
		t.Fatal("cycle order is low, medium, high")
	}
	if NextVerbosity("bogus") != "high" || VerbosityTitle("low") != "Verbosity: Low" {
		t.Fatal("unknown level counts as medium")
	}
}

func TestMediumLeavesRowsAsBuilt(t *testing.T) {
	base := BuildRows(v22Messages(), RowOpts{Grouping: GroupAuto})
	for _, level := range []string{"medium", "high"} {
		got := BuildRows(v22Messages(), RowOpts{Grouping: GroupAuto, SessionID: "s", State: v22State(level)})
		if len(got) != len(base) {
			t.Fatalf("%s: %d rows, want %d", level, len(got), len(base))
		}
		for i := range got {
			if got[i].ID != base[i].ID || got[i].Kind != base[i].Kind || got[i].Version != base[i].Version {
				t.Fatalf("%s: row %d differs", level, i)
			}
		}
	}
}

func TestLowFoldsRunsIntoOneSummaryWithAllParts(t *testing.T) {
	rows := BuildRows(v22Messages(), RowOpts{Grouping: GroupAuto, SessionID: "s", State: v22State("low")})
	var act []Row
	for _, r := range rows {
		if r.Kind == RowActivity {
			act = append(act, r)
		}
	}
	if len(act) != 1 {
		t.Fatalf("want one Activity_Summary, got %v", kinds(rows))
	}
	c := CountActivity(act[0].Parts)
	if c.Commands != 2 || c.Edits != 1 || c.Reads != 1 || c.Searches != 1 || c.Thoughts != 1 || c.Other != 0 {
		t.Fatalf("counts %+v", c)
	}
	if c.Total() != len(act[0].Parts) || len(act[0].Children) == 0 {
		t.Fatalf("parts lost: total %d parts %d", c.Total(), len(act[0].Parts))
	}
	if got := c.Text(); got != "2 commands, 1 edit, 1 read, 1 search, 1 thought" {
		t.Fatalf("text %q", got)
	}
	if h := ActivityHeader(act[0], false); !strings.HasPrefix(h, "▸ 2 commands") {
		t.Fatalf("header %q", h)
	}
	if h := ActivityHeader(act[0], true); !strings.HasPrefix(h, "▾ ") {
		t.Fatalf("expanded header %q", h)
	}
	// The text rows stay and the summary sits between them.
	if kinds(rows)[0] != RowUser || kinds(rows)[len(rows)-1] != RowAssistantText {
		t.Fatalf("rows %v", kinds(rows))
	}
	// A low fold from RowOpts is not folded a second time.
	again := BuildRows(v22Messages(), RowOpts{Grouping: GroupAuto, Verbosity: VerbosityLow, SessionID: "s", State: v22State("low")})
	if len(again) != len(rows) {
		t.Fatalf("double fold: %d vs %d", len(again), len(rows))
	}
}

func TestActivitySummaryLinesCollapsedAndExpanded(t *testing.T) {
	SetChildRenderer(func(r Row, ctx RowRenderCtx) []string { return []string{"child " + r.ID} })
	defer SetChildRenderer(nil)
	ms := v22Messages()
	ms[1].Parts[1] = part("p2", "tool", `{"tool":"bash","status":"error"}`)
	rows := BuildRows(ms, RowOpts{Grouping: GroupAuto, SessionID: "s", State: v22State("low")})
	var act Row
	for _, r := range rows {
		if r.Kind == RowActivity {
			act = r
		}
	}
	ctx := RowRenderCtx{Width: 60}
	col := ActivityLines(act, ctx)
	if len(col) != 2 || !strings.Contains(col[1], "a1/p2") {
		t.Fatalf("collapsed keeps only the failed part: %q", col)
	}
	ctx.Expanded = true
	exp := ActivityLines(act, ctx)
	if len(exp) != 1+len(act.Children) || !strings.HasPrefix(exp[0], "▾ ") {
		t.Fatalf("expanded: %q", exp)
	}
}

func v22Compaction(id, data string) Row {
	ms := []*store.MessageState{msg("m", "assistant", "t", part(id, "compaction", data))}
	return BuildRows(ms, RowOpts{SessionID: "fold-" + id})[0]
}

func TestFoldableOnlyCompletedWithSummary(t *testing.T) {
	cases := map[string]bool{
		`{"summary":"kept the plan"}`:                      true,
		`{"summary":"kept","status":"completed"}`:          true,
		`{"summary":""}`:                                   false,
		`{"summary":"   "}`:                                false,
		`{"summary":"x","status":"running"}`:               false,
		`{"summary":"x","status":"failed"}`:                false,
		`{}`:                                               false,
		`{"through_message_id":"m1","summary":"has text"}`: true,
	}
	for data, want := range cases {
		r := v22Compaction("c", data)
		if Foldable(r) != want {
			t.Errorf("%s: Foldable=%v want %v", data, Foldable(r), want)
		}
		if f := ToggleFold(nil, r); !want && len(f) != 0 {
			t.Errorf("%s: a row that cannot fold changed the state", data)
		}
	}
	if Foldable(Row{Kind: RowTool}) {
		t.Fatal("a tool row is never foldable")
	}
}

// Property 95: toggling twice restores the state, only foldable rows change.
func TestToggleFoldIsAnInvolution(t *testing.T) {
	r := v22Compaction("c", `{"summary":"s"}`)
	f := ToggleFold(nil, r)
	if !f.Folded(r.ID) {
		t.Fatal("first toggle folds")
	}
	if g := ToggleFold(f, r); g.Folded(r.ID) || len(g) != 0 {
		t.Fatalf("second toggle restores: %v", g)
	}
	if len(f) != 1 {
		t.Fatal("input state must not change")
	}
}

func TestFindUnfoldsAndLowestFoldable(t *testing.T) {
	a := v22Compaction("a", `{"summary":"alpha plan"}`)
	b := v22Compaction("b", `{"summary":"beta plan"}`)
	rows := []Row{a, {Kind: RowUser, ID: "u"}, b}
	if i, ok := LowestFoldable(rows, 0, 2); !ok || i != 2 {
		t.Fatalf("lowest in view: %d %v", i, ok)
	}
	if i, ok := LowestFoldable(rows, 0, 1); !ok || i != 0 {
		t.Fatalf("lowest in view range 0..1: %d %v", i, ok)
	}
	if i, ok := LowestFoldable(rows, 1, 1); !ok || i != 2 {
		t.Fatalf("falls back to the lowest overall: %d %v", i, ok)
	}
	if _, ok := LowestFoldable([]Row{{Kind: RowUser}}, 0, 0); ok {
		t.Fatal("no foldable row disables the action")
	}
	f := ToggleFold(ToggleFold(nil, a), b)
	g := UnfoldMatching(f, []Row{withText(a, "alpha plan"), withText(b, "beta plan")}, "BETA")
	if !g.Folded(a.ID) || g.Folded(b.ID) {
		t.Fatalf("find must unfold only the match: %v", g)
	}
	if h := UnfoldMatching(f, nil, ""); len(h) != 2 {
		t.Fatal("an empty query unfolds nothing")
	}
}

func withText(r Row, s string) Row { r.Text = s; return r }

func TestCompactionRowShowsSignAndSummary(t *testing.T) {
	ms := []*store.MessageState{msg("m", "assistant", "t", part("c", "compaction", `{"summary":"line one\nline two"}`))}
	opts := RowOpts{SessionID: "fold-render"}
	defer SetFolds("fold-render", nil)
	rows := BuildRows(ms, opts)
	ctx := RowRenderCtx{Width: 40, Profile: theme.Profile{NoColor: true}}
	unfolded := DecorateLines(rows[0], ctx, []string{"• compaction"})
	if !strings.HasPrefix(unfolded[0], "− ") || len(unfolded) != 3 || !strings.Contains(unfolded[1], "line one") {
		t.Fatalf("unfolded %q", unfolded)
	}
	SetFolds("fold-render", ToggleFold(nil, rows[0]))
	rows2 := BuildRows(ms, opts)
	if rows2[0].Version == rows[0].Version {
		t.Fatal("the fold must change the row version so the render cache redraws it")
	}
	folded := DecorateLines(rows2[0], ctx, []string{"• compaction"})
	if len(folded) != 1 || !strings.HasPrefix(folded[0], "+ ") {
		t.Fatalf("folded %q", folded)
	}
	for _, l := range append(unfolded, folded...) {
		if render.Width(l) > 40 {
			t.Fatalf("line wider than the row: %q", l)
		}
	}
	// A running compaction is drawn as before.
	run := BuildRows([]*store.MessageState{msg("m", "assistant", "t", part("c", "compaction", `{"summary":"s","status":"running"}`))}, opts)
	if out := DecorateLines(run[0], ctx, []string{"• compaction"}); len(out) != 1 || out[0] != "• compaction" {
		t.Fatalf("running compaction changed: %q", out)
	}
}

func TestExpandForVerbosityHighExpandsAndLowCollapses(t *testing.T) {
	rows := BuildRows(v22Messages(), RowOpts{Grouping: GroupAuto})
	st := store.ExpandState{Rows: map[string]bool{rows[1].ID: false}}
	hi := ExpandForVerbosity(st, "high", rows)
	if !hi.Tools || !hi.Reasoning || len(hi.Rows) != 0 {
		t.Fatalf("high %+v", hi)
	}
	if len(st.Rows) != 1 {
		t.Fatal("input changed")
	}
	lo := ExpandForVerbosity(hi, "medium", rows)
	if lo.Tools || lo.Reasoning {
		t.Fatalf("medium %+v", lo)
	}
}
