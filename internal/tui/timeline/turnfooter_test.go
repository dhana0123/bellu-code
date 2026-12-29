package timeline

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

var tfANSI = regexp.MustCompile("\x1b\\[[0-9;]*m")

func tfPlain(lines []string) string { return tfANSI.ReplaceAllString(strings.Join(lines, "\n"), "") }

func tfAsst(id, turn string, created, completed int64, mod func(*wire.Message)) *store.MessageState {
	m := &store.MessageState{Meta: wire.Message{
		ID: id, Role: "assistant", TurnID: turn, Agent: "build", ProviderID: "p", ModelID: "m1",
		TimeCreated: created, TimeCompleted: completed,
	}}
	if mod != nil {
		mod(&m.Meta)
	}
	return m
}

func tfUser(id, turn string, created int64) *store.MessageState {
	return &store.MessageState{Meta: wire.Message{ID: id, Role: "user", TurnID: turn, TimeCreated: created},
		Parts: []store.PartState{part(id+"p", "text", `{"text":"hi"}`)}}
}

func tfText(m *store.MessageState) *store.MessageState {
	m.Parts = append(m.Parts, part(m.Meta.ID+"p", "text", `{"text":"yo"}`))
	return m
}

func tfFooters(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		if r.Kind == RowTurnFooter {
			out = append(out, r)
		}
	}
	return out
}

func TestTokensPerSecondIsTokenSumOverTimeSum(t *testing.T) {
	got, ok := TokensPerSecond([]Step{{Tokens: 100, Created: 0, Completed: 2000}, {Tokens: 50, Created: 5000, Completed: 6000}})
	if !ok || got != 50 {
		t.Fatalf("got %v %v, want 50", got, ok)
	}
	for _, steps := range [][]Step{
		nil,
		{{Tokens: 0, Created: 0, Completed: 1000}},
		{{Tokens: 10, Created: 5, Completed: 5}},
		{{Tokens: 10, Created: 0, Completed: 0}},
		{{Tokens: 10, Created: 0, Completed: 1000}, {Tokens: 10, Created: 0}},
	} {
		if _, ok := TokensPerSecond(steps); ok {
			t.Fatalf("%v: want no speed", steps)
		}
	}
}

// Feature: bellu-code-tui, Property 89: Tokens per second is the token sum over the time sum
// **Validates: Requirements 22.24, 22.25**
func TestPropTokensPerSecondScalesWithTime(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 6).Draw(t, "n")
		k := int64(rapid.IntRange(2, 9).Draw(t, "k"))
		var a, b []Step
		for i := 0; i < n; i++ {
			tok := int64(rapid.IntRange(1, 5000).Draw(t, "tok"))
			dur := int64(rapid.IntRange(1, 100000).Draw(t, "dur"))
			start := int64(rapid.IntRange(0, 1000).Draw(t, "start"))
			a = append(a, Step{tok, start, start + dur})
			b = append(b, Step{tok, start, start + dur*k})
		}
		x, ok1 := TokensPerSecond(a)
		y, ok2 := TokensPerSecond(b)
		if !ok1 || !ok2 || x < 0 || y < 0 {
			t.Fatalf("speeds %v %v", x, y)
		}
		if d := x/float64(k) - y; d > 1e-6*x || d < -1e-6*x {
			t.Fatalf("x/k=%v y=%v", x/float64(k), y)
		}
	})
}

func TestTurnFooterRowFollowsTheFinishedTurn(t *testing.T) {
	msgs := []*store.MessageState{
		tfUser("u", "t1", 1000),
		tfText(tfAsst("a", "t1", 1500, 5500, func(m *wire.Message) { m.TokensOutput, m.TokensReasoning = 80, 20 })),
	}
	rows := BuildRows(msgs, RowOpts{})
	fr := tfFooters(rows)
	if len(fr) != 1 || rows[len(rows)-1].Kind != RowTurnFooter {
		t.Fatalf("rows %v", kinds(rows))
	}
	in := fr[0].Ext.(TurnInfo)
	if in.DurationMs != 4500 || !in.HasTPS || in.TPS != 100.0/4.0 {
		t.Fatalf("info %+v", in)
	}
	out := tfPlain(TurnFooter(in, 80, testProfile(t, false), 1))
	if out != "◆ Secure Build · m1 · 4s · 25.0 tok/s" {
		t.Fatalf("footer %q", out)
	}
}

func TestTurnFooterNotDrawnWhileRunningOrUnknown(t *testing.T) {
	cases := map[string][]*store.MessageState{
		"running":        {tfUser("u", "t", 10), tfText(tfAsst("a", "t", 20, 0, nil))},
		"tool calls":     {tfUser("u", "t", 10), tfText(tfAsst("a", "t", 20, 30, func(m *wire.Message) { m.FinishReason = "tool_calls" }))},
		"no user":        {tfText(tfAsst("a", "t", 20, 30, nil))},
		"negative":       {tfUser("u", "t", 90), tfText(tfAsst("a", "t", 20, 30, nil))},
		"unknown create": {tfUser("u", "t", 0), tfText(tfAsst("a", "t", 20, 30, nil))},
	}
	for name, msgs := range cases {
		if fr := tfFooters(BuildRows(msgs, RowOpts{})); len(fr) != 0 {
			t.Errorf("%s: footer drawn", name)
		}
	}
}

func TestTurnFooterTurnBoundaries(t *testing.T) {
	// Two assistant messages of one turn id give one footer, the last one's.
	msgs := []*store.MessageState{
		tfUser("u1", "", 0+1),
		tfText(tfAsst("a1", "t1", 10, 20, func(m *wire.Message) { m.FinishReason = "tool_calls" })),
		tfText(tfAsst("a2", "t1", 20, 3001, nil)),
		tfUser("u2", "", 4000),
		tfText(tfAsst("a3", "", 4010, 4100, nil)),
	}
	fr := tfFooters(BuildRows(msgs, RowOpts{}))
	if len(fr) != 2 || fr[0].MessageID != "a2" || fr[1].MessageID != "a3" {
		t.Fatalf("footers %+v", fr)
	}
	if d := fr[0].Ext.(TurnInfo).DurationMs; d != 3000 {
		t.Fatalf("duration %d, want completion of last minus user creation", d)
	}
}

func TestTurnFooterInterruptedAndDetailed(t *testing.T) {
	msgs := []*store.MessageState{
		tfUser("u", "t", 0+1),
		{Meta: wire.Message{ID: "a1", Role: "assistant", TurnID: "t", Agent: "plan", ModelID: "m", TokensInput: 10, TokensCacheRead: 5, TokensCacheWrite: 1,
			TokensOutput: 7, TokensReasoning: 3, TimeCreated: 2, TimeCompleted: 1001, Outcome: "aborted"},
			Parts: []store.PartState{part("t1", "tool", `{"tool":"read","status":"completed"}`), part("t2", "tool", `{"tool":"bash","status":"error"}`)}},
	}
	st := store.NewState()
	st.Prefs.Ext = map[string]any{prefs.KeyTurnSummary: prefs.TurnSummaryDetailed}
	fr := tfFooters(BuildRows(msgs, RowOpts{State: &st}))
	if len(fr) != 1 {
		t.Fatal("no footer")
	}
	got := tfPlain(TurnFooter(fr[0].Ext.(TurnInfo), 120, testProfile(t, false), 1))
	if got != "≡ Secure Plan · m · 1s · interrupted · 16 in · 10 out · 2 tools · 10.0 tok/s" {
		t.Fatalf("got %q", got)
	}
}

func TestTurnFooterPrefs(t *testing.T) {
	msgs := []*store.MessageState{tfUser("u", "t", 1), tfText(tfAsst("a", "t", 2, 2002, func(m *wire.Message) { m.TokensOutput = 10 }))}
	build := func(level string, tps bool) []Row {
		st := store.NewState()
		st.Prefs.Ext = map[string]any{prefs.KeyTurnSummary: level, prefs.KeyTPS: tps}
		return tfFooters(BuildRows(msgs, RowOpts{State: &st}))
	}
	if len(build("off", true)) != 0 {
		t.Fatal("off draws a footer")
	}
	in := build("basic", false)[0].Ext.(TurnInfo)
	if strings.Contains(tfPlain(TurnFooter(in, 100, testProfile(t, false), 1)), "tok/s") {
		t.Fatal("tui.tps=false still shows the speed")
	}
	in = build("basic", true)[0].Ext.(TurnInfo)
	if !strings.Contains(tfPlain(TurnFooter(in, 100, testProfile(t, false), 1)), "5.0 tok/s") {
		t.Fatal("speed missing")
	}
	in.Level = prefs.TurnSummaryOff
	if len(TurnFooter(in, 100, testProfile(t, false), 1)) != 0 {
		t.Fatal("off level draws lines")
	}
}

// Feature: bellu-code-tui, Property 90: The Turn_Footer follows the turn and the width
// **Validates: Requirements 22.21, 22.22, 22.23**
func TestPropTurnFooterFollowsWidth(t *testing.T) {
	prof := testProfile(t, false)
	termtest.Check(t, func(t *rapid.T) {
		w := rapid.IntRange(1, 140).Draw(t, "width")
		in := TurnInfo{
			Agent: "build", Model: "model-x", DurationMs: int64(rapid.IntRange(0, 5000000).Draw(t, "dur")),
			Interrupted: rapid.Bool().Draw(t, "int"), Level: rapid.SampledFrom([]string{"basic", "detailed"}).Draw(t, "level"),
			Tools: rapid.IntRange(0, 50).Draw(t, "tools"), TokensIn: 12345, TokensOut: 678, ShowTPS: true, HasTPS: true, TPS: 3.5,
		}
		lines := TurnFooter(in, w, prof, 1)
		for _, l := range lines {
			if render.Width(l) > w {
				t.Fatalf("line wider than %d: %q", w, tfPlain([]string{l}))
			}
		}
		if w < 12 {
			return // the pieces are cut at a width this small
		}
		all := tfPlain(lines)
		dur := FooterDuration(in.DurationMs)
		hasModel := strings.Contains(all, "model-x")
		hasDur := strings.Contains(strings.ReplaceAll(all, "\n", " "), " "+dur) || strings.HasPrefix(all, dur)
		if hasModel != (w >= 28) {
			t.Fatalf("w=%d model=%v in %q", w, hasModel, all)
		}
		if w >= 28 && w < 36 && strings.Contains(all, " · "+dur) {
			t.Fatalf("w=%d duration shown in %q", w, all)
		}
		if (w < 28 || w >= 36) && !hasDur {
			t.Fatalf("w=%d duration %q missing in %q", w, dur, all)
		}
		if strings.Contains(all, "interrupted") != in.Interrupted {
			t.Fatalf("interrupted mismatch in %q", all)
		}
		if strings.Contains(all, "tools") != (in.Level == "detailed") {
			t.Fatalf("detail missing in %q", all)
		}
	})
}

func TestTurnFooterNoColorHasNoColorCodes(t *testing.T) {
	in := TurnInfo{Agent: "build", Model: "m", DurationMs: 5000, Level: "basic"}
	for _, l := range TurnFooter(in, 60, theme.Profile{NoColor: true}, 0.3) {
		if strings.Contains(l, "38;") {
			t.Fatalf("color in %q", l)
		}
	}
}

func TestTurnFooterFadeInEndsAtTheFinalColor(t *testing.T) {
	prof := testProfile(t, false)
	in := TurnInfo{Agent: "build", Model: "m", DurationMs: 5000, Level: "basic", CompletedAt: 1000}
	oldClock, oldAnim := clock, render.Animations()
	defer func() { clock = oldClock; render.SetAnimations(oldAnim) }()
	render.SetAnimations(true)
	at := func(ms int64) float64 {
		clock = func() time.Time { return time.UnixMilli(ms) }
		return fadeFraction(in.CompletedAt)
	}
	if at(1000) != 0 || at(1150) != 0.5 || at(1300) != 1 || at(9999) != 1 || at(500) != 0 {
		t.Fatal("fade fraction")
	}
	first := strings.Join(TurnFooter(in, 60, prof, 0), "")
	final := strings.Join(TurnFooter(in, 60, prof, 1), "")
	if first == final {
		t.Fatal("the faded frame equals the final one")
	}
	render.SetAnimations(false)
	if at(1000) != 1 {
		t.Fatal("animations off must give the final value")
	}
}
