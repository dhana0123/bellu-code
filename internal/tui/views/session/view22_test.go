package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func v22Many(n int) []wire.MessageWithParts {
	var out []wire.MessageWithParts
	for i := 1; i <= n; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		out = append(out, textMsg(fmt.Sprintf("m%03d", i), "s1", role, int64(i), fmt.Sprintf("message number %d", i)))
	}
	return out
}

func v22Part(id, mid, typ, data string) wire.Part {
	return wire.Part{ID: id, MessageID: mid, SessionID: "s1", Type: typ, Data: json.RawMessage(data)}
}

// v22Tools is a user prompt followed by one assistant message with tool runs.
func v22Tools() []wire.MessageWithParts {
	return []wire.MessageWithParts{
		textMsg("m1", "s1", "user", 1, "please look"),
		{
			Message: wire.Message{ID: "m2", SessionID: "s1", Seq: 2, Role: "assistant", TurnID: "t1", TimeCreated: 1700000000002},
			Parts: []wire.Part{
				v22Part("a", "m2", "reasoning", `{"text":"thinking about it"}`),
				v22Part("b", "m2", "tool", `{"tool":"bash","status":"completed","input":{"command":"ls"}}`),
				v22Part("c", "m2", "tool", `{"tool":"edit","status":"completed"}`),
				v22Part("d", "m2", "text", `{"text":"all done"}`),
			},
		},
	}
}

func v22Compaction() []wire.MessageWithParts {
	return []wire.MessageWithParts{
		textMsg("m1", "s1", "user", 1, "hello"),
		{
			Message: wire.Message{ID: "m2", SessionID: "s1", Seq: 2, Role: "assistant", TurnID: "t1", TimeCreated: 1700000000002},
			Parts:   []wire.Part{v22Part("c", "m2", "compaction", `{"summary":"the plan was to ship it"}`)},
		},
	}
}

func (r *rig) lastColumn() []string {
	var out []string
	box := false
	for _, l := range strings.Split(r.screen(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "╭") {
			box = true // the Composer box starts: its edge is not the scrollbar
		}
		if box {
			out = append(out, " ")
			continue
		}
		rs := []rune(l)
		if len(rs) > 0 {
			out = append(out, string(rs[len(rs)-1]))
		}
	}
	return out
}

func countOf(cells []string, s string) int {
	n := 0
	for _, c := range cells {
		if c == s {
			n++
		}
	}
	return n
}

func TestScrollbarIsOffByDefaultAndShowsAfterTheToggle(t *testing.T) {
	r := newRig(t, 100, 24, v22Many(60)...)
	r.screen()
	if got := countOf(r.lastColumn(), "┃") + countOf(r.lastColumn(), "│"); got != 0 {
		t.Fatalf("scrollbar drawn by default: %d cells", got)
	}
	r.h.Send(app.RunAction{Action: keys.ActToggleScrollbar})
	col := r.lastColumn()
	if countOf(col, "┃") < 1 || countOf(col, "│") < 1 {
		t.Fatalf("no scrollbar after the toggle: %q", col)
	}
	// Pinned to the bottom: the thumb touches the last Timeline row, and the
	// column before the bar is blank.
	if r.v.sess("s1").scroll.Pinned != true {
		t.Fatal("expected the timeline pinned to the bottom")
	}
	last := -1
	for i, c := range col {
		if c == "┃" {
			last = i
		}
	}
	if next := col[last+1]; next == "│" {
		t.Fatalf("thumb is not at the bottom of the track: %q", col)
	}
	// The palette title follows the value.
	titles := func() string {
		var out []string
		for _, it := range keys.Palette(keys.Resolved{}, "scrollbar").Items {
			out = append(out, it.Title)
		}
		return strings.Join(out, "|")
	}
	if got := titles(); !strings.Contains(got, "Hide session scrollbar") {
		t.Fatalf("palette titles %q", got)
	}
	r.h.Send(app.RunAction{Action: keys.ActToggleScrollbar})
	if got := titles(); !strings.Contains(got, "Show session scrollbar") {
		t.Fatalf("palette titles %q", got)
	}
	if countOf(r.lastColumn(), "┃") != 0 {
		t.Fatal("scrollbar still drawn after switching it off")
	}
}

func TestScrollbarReservesNothingWhenContentFits(t *testing.T) {
	r := newRig(t, 100, 24, v22Many(2)...)
	r.h.Send(app.RunAction{Action: keys.ActToggleScrollbar})
	if got := countOf(r.lastColumn(), "┃") + countOf(r.lastColumn(), "│"); got != 0 {
		t.Fatalf("scrollbar for fitting content: %d cells", got)
	}
}

func (r *rig) mouse(kind string, x, y int) {
	m := tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}
	switch kind {
	case "click":
		r.h.Send(tea.MouseClickMsg(m))
	case "motion":
		r.h.Send(tea.MouseMotionMsg(m))
	case "release":
		r.h.Send(tea.MouseReleaseMsg(m))
	}
}

func TestScrollbarClickPagesAndDragScrolls(t *testing.T) {
	r := newRig(t, 100, 24, v22Many(80)...)
	r.h.Send(app.RunAction{Action: keys.ActToggleScrollbar})
	r.screen()
	x := extOf(r.v)
	g := x.geo
	if g.size == 0 || g.rows < 5 {
		t.Fatalf("no geometry: %+v", g)
	}
	ox, oy := r.h.Model().RouteOrigin()
	col := ox + g.col
	row := func(i int) int { return oy + g.top + i }
	s := r.v.sess("s1")
	before := s.layout.Offset(s.scroll, s.viewport)

	// A click above the thumb scrolls one page up.
	r.mouse("click", col, row(0))
	r.screen()
	after := s.layout.Offset(s.scroll, s.viewport)
	if want := before - s.viewport; after != want {
		t.Fatalf("page up: offset %d -> %d, want %d", before, after, want)
	}
	// A click below the thumb scrolls one page down.
	g = x.geo
	r.mouse("click", col, row(g.rows-1))
	r.screen()
	if got := s.layout.Offset(s.scroll, s.viewport); got != before {
		t.Fatalf("page down: offset %d, want %d", got, before)
	}

	// Dragging the thumb to the top scrolls to the first row.
	g = x.geo
	r.mouse("click", col, row(g.pos))
	if !x.drag.on {
		t.Fatal("a press on the thumb must start a drag")
	}
	r.mouse("motion", col, row(0)-3)
	r.mouse("release", col, row(0))
	if x.drag.on {
		t.Fatal("release must end the drag")
	}
	r.screen()
	if got := s.layout.Offset(s.scroll, s.viewport); got != 0 {
		t.Fatalf("dragged to the top: offset %d", got)
	}
	r.want(t, "message number 1")
	// Dragging half way scrolls about half the content.
	g = x.geo
	r.mouse("click", col, row(g.pos))
	r.mouse("motion", col, row((g.rows-g.size)/2))
	r.mouse("release", col, row((g.rows-g.size)/2))
	r.screen()
	total, vp := s.layout.Total(), s.viewport
	if got, mid := s.layout.Offset(s.scroll, vp), (total-vp)/2; got < mid-total/10 || got > mid+total/10 {
		t.Fatalf("half way drag: offset %d, middle %d of %d", got, mid, total)
	}
}

func TestScrollOnSend(t *testing.T) {
	send := func(r *rig, id string) {
		in := wire.Message{ID: id, SessionID: "s1", Seq: 900, Role: "user", TimeCreated: 1700000009000}
		r.h.SendAll(store.MessageUpdated{Data: wire.MessageUpdatedData{Message: in}},
			store.PartUpdated{Data: wire.PartUpdatedData{Part: v22Part(id+"-p", id, "text", `{"text":"fresh prompt"}`)}})
		r.screen()
	}
	r := newRig(t, 100, 24, v22Many(80)...)
	r.screen()
	r.h.Send(app.RunAction{Action: keys.ActPageUp})
	r.screen()
	if r.v.sess("s1").scroll.Pinned {
		t.Fatal("page up must unpin")
	}
	send(r, "m900")
	if !r.v.sess("s1").scroll.Pinned {
		t.Fatal("bottom: sending must follow the newest row")
	}
	r.want(t, "fresh prompt")

	// keep: the position stays.
	r.h.Send(app.RunAction{Action: keys.ActSubmitScrollToggle})
	if got := r.h.Model().State().Prefs.String(prefs.KeySubmitScroll); got != prefs.SubmitScrollKeep {
		t.Fatalf("pref %q", got)
	}
	r.h.Send(app.RunAction{Action: keys.ActPageUp})
	r.screen()
	send(r, "m901")
	if r.v.sess("s1").scroll.Pinned {
		t.Fatal("keep: the timeline must not move")
	}
}

func TestVerbosityLowSummaryHighExpandsAndCycleReturns(t *testing.T) {
	r := newRig(t, 100, 30, v22Tools()...)
	r.want(t, "please look", "all done")
	level := func() string { return r.h.Model().State().Prefs.String(prefs.KeyVerbosity) }
	if level() != "medium" {
		t.Fatalf("default %q", level())
	}
	r.h.Send(app.RunAction{Action: keys.ActVerbosityCycle}) // high
	if level() != "high" {
		t.Fatalf("after one cycle %q", level())
	}
	r.screen()
	if !r.v.sess("s1").expand.Tools || !r.v.sess("s1").expand.Reasoning {
		t.Fatal("high must expand tools and reasoning")
	}
	r.h.Send(app.RunAction{Action: keys.ActVerbosityCycle}) // low
	if level() != "low" {
		t.Fatalf("after two cycles %q", level())
	}
	r.want(t, "▸ 1 command, 1 edit, 1 thought", "please look", "all done")
	r.wantNot(t, "ls")
	if r.v.sess("s1").expand.Tools {
		t.Fatal("low must collapse the groups again")
	}
	// The expand action shows the parts the summary stands for.
	r.h.Send(app.RunAction{Action: keys.ActToggleActivity})
	r.want(t, "▾ 1 command, 1 edit, 1 thought", "Thinking")
	r.h.Send(app.RunAction{Action: keys.ActToggleActivity})
	r.want(t, "▸ 1 command, 1 edit, 1 thought")
	r.h.Send(app.RunAction{Action: keys.ActVerbosityCycle}) // medium
	if level() != "medium" {
		t.Fatalf("after three cycles %q", level())
	}
	r.wantNot(t, "▸ 1 command")
	for _, it := range keys.Palette(keys.Resolved{}, "verbosity").Items {
		if it.Action == keys.ActVerbosityCycle && it.Title != "Verbosity: Medium" {
			t.Fatalf("title %q", it.Title)
		}
	}
}

func TestCompactionFoldActionAndClick(t *testing.T) {
	r := newRig(t, 100, 24, v22Compaction()...)
	t.Cleanup(func() { timeline.SetFolds("s1", nil) })
	r.want(t, "− Compaction summary", "the plan was to ship it")
	r.h.Send(app.RunAction{Action: keys.ActToggleCompaction})
	r.want(t, "+ Compaction summary")
	r.wantNot(t, "the plan was to ship it")
	r.h.Send(app.RunAction{Action: keys.ActToggleCompaction})
	r.want(t, "− Compaction summary", "the plan was to ship it")

	// A click on the row folds it.
	r.screen()
	s := r.v.sess("s1")
	ox, oy := r.h.Model().RouteOrigin()
	line := -1
	for i, l := range strings.Split(r.screen(), "\n") {
		if strings.Contains(l, "− Compaction summary") {
			line = i
		}
	}
	if line < 0 {
		t.Fatal("no compaction row")
	}
	_ = s
	r.mouse("click", ox+r.v.mainX+2, line)
	_ = oy
	r.want(t, "+ Compaction summary")
}

func TestCompactionActionNeedsAFoldableRow(t *testing.T) {
	r := newRig(t, 100, 24, v22Many(2)...)
	r.h.Send(app.RunAction{Action: keys.ActToggleCompaction})
	r.want(t, "No compaction summary to fold")
}

func TestFindUnfoldsAMatchingCompactionSummary(t *testing.T) {
	r := newRig(t, 100, 24, v22Compaction()...)
	t.Cleanup(func() { timeline.SetFolds("s1", nil) })
	r.h.Send(app.RunAction{Action: keys.ActToggleCompaction})
	r.want(t, "+ Compaction summary")
	s := r.v.sess("s1")
	s.find = findState{Open: true, Query: "ship"}
	r.h.Send(store.Resized{Size: store.Size{Width: 100, Height: 24}}) // draw again
	r.want(t, "− Compaction summary", "the plan was to", "ship it")
}
