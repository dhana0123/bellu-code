package perf

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// strict reports whether the thresholds of the requirements apply as written.
// Otherwise they are relaxed 3x so shared CI machines do not flake.
func strict() bool { return os.Getenv("BELLU_TUI_PERF") == "1" }

func limit(d time.Duration) time.Duration {
	if strict() {
		return d
	}
	return 3 * d
}

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("performance thresholds skipped under -short")
	}
}

func check(t *testing.T, name string, got, want time.Duration) {
	t.Helper()
	t.Logf("%s: %v (limit %v, strict=%v)", name, got.Round(time.Microsecond), want, strict())
	if got > want {
		t.Errorf("%s: %v exceeds %v", name, got, want)
	}
}

func p95(ds []time.Duration) time.Duration {
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	idx := (len(s)*95 + 99) / 100
	if idx > len(s) {
		idx = len(s)
	}
	return s[idx-1]
}

// fakeAPI is a Core that answers at once.
type fakeAPI struct {
	msgs     map[string][]wire.MessageWithParts
	sessions []wire.SessionInfo
}

func (f *fakeAPI) Messages(_ context.Context, id string) ([]wire.MessageWithParts, error) {
	return f.msgs[id], nil
}
func (f *fakeAPI) Permissions(context.Context) ([]wire.PermissionRequest, error) { return nil, nil }
func (f *fakeAPI) Questions(context.Context) ([]wire.QuestionRequest, error)     { return nil, nil }
func (f *fakeAPI) AllSessions(context.Context) ([]wire.SessionInfo, error)       { return f.sessions, nil }
func (f *fakeAPI) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fakeAPI) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (f *fakeAPI) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}

// dropLoads is a runner that never delivers session messages, so a load stays pending.
type dropLoads struct{ app.EffectRunner }

func (d dropLoads) Run(ctx context.Context, e store.Effect) []any {
	if e.Kind == store.EffLoadMessages {
		return nil
	}
	return d.EffectRunner.Run(ctx, e)
}

func mkMessages(n int) []wire.MessageWithParts {
	out := make([]wire.MessageWithParts, n)
	for i := range out {
		id := fmt.Sprintf("m%05d", i)
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		text := fmt.Sprintf("message %d: the quick brown fox jumps over the lazy dog, again and again to fill a line or two of the timeline.", i)
		if i%7 == 0 {
			text += "\n\n- item one\n- item two\n\n`inline code` and **bold** text"
		}
		data, _ := json.Marshal(map[string]string{"text": text})
		out[i] = wire.MessageWithParts{
			Message: wire.Message{ID: id, SessionID: "s1", Seq: int64(i + 1), Role: role, TimeCreated: 1700000000000 + int64(i)},
			Parts:   []wire.Part{{ID: id + "-p", MessageID: id, SessionID: "s1", Type: "text", Data: data}},
		}
	}
	return out
}

func newFake(n int) *fakeAPI {
	return &fakeAPI{
		msgs: map[string][]wire.MessageWithParts{"s1": mkMessages(n)},
		sessions: []wire.SessionInfo{{ID: "s1", Title: "Work", ProjectID: "p1", Agent: "build", Directory: "/home/u/proj", TimeUpdated: 3,
			Model: &wire.ModelRef{ProviderID: "pr", ModelID: "m1"}}},
	}
}

func newHeadless(f *fakeAPI, wrap func(app.EffectRunner) app.EffectRunner) *app.Headless {
	reg := app.NewRegistry()
	session.Register(reg, session.Deps{Files: statefiles.NewMemory(), Profile: theme.Profile{NoColor: true}})
	var runner app.EffectRunner = &app.Runner{API: f, Sleep: func(context.Context, time.Duration) error { return context.Canceled }}
	if wrap != nil {
		runner = wrap(runner)
	}
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default()}, 100, 40)
}

func open(h *app.Headless, f *fakeAPI) {
	h.SendAll(api.StreamConnMsg{State: api.StreamConnected},
		store.SessionCreated{Data: wire.SessionData{Session: f.sessions[0]}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}},
	)
}

func key(code rune, text string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Text: text} }

func lastText(n int) string { return fmt.Sprintf("message %d:", n-1) }

// ---- Requirement 17.1 ----

func TestFirstFrameP95(t *testing.T) {
	skipShort(t)
	f := newFake(0)
	var ds []time.Duration
	for i := 0; i < 20; i++ {
		start := time.Now()
		h := newHeadless(f, nil)
		if h.View() == "" {
			t.Fatal("no first frame")
		}
		ds = append(ds, time.Since(start))
	}
	check(t, "first frame p95", p95(ds), limit(500*time.Millisecond))
}

func BenchmarkFirstFrame(b *testing.B) {
	f := newFake(0)
	for i := 0; i < b.N; i++ {
		newHeadless(f, nil)
	}
}

// ---- Requirement 17.2 ----

func openLarge(f *fakeAPI) (*app.Headless, time.Duration) {
	h := newHeadless(f, nil)
	start := time.Now()
	open(h, f)
	return h, time.Since(start)
}

func TestOpen1000(t *testing.T) {
	skipShort(t)
	f := newFake(1000)
	var ds []time.Duration
	for i := 0; i < 20; i++ {
		h, d := openLarge(f)
		if !strings.Contains(h.View(), lastText(1000)) {
			t.Fatalf("newest message not visible:\n%s", h.View())
		}
		ds = append(ds, d)
	}
	check(t, "open 1,000 messages p95", p95(ds), limit(time.Second))
}

func BenchmarkOpen1000(b *testing.B) {
	f := newFake(1000)
	for i := 0; i < b.N; i++ {
		openLarge(f)
	}
}

// ---- Requirement 17.3 and the 50 ms row update ----

func TestStreamedRowUpdate500(t *testing.T) {
	skipShort(t)
	f := newFake(500)
	h, _ := openLarge(f)
	id := "m00499"
	var worst time.Duration
	for i := 0; i < 50; i++ {
		start := time.Now()
		h.Send(store.PartDelta{Kind: store.DeltaText, Data: wire.PartDeltaData{SessionID: "s1", MessageID: id, PartID: id + "-p", Delta: " tok"}})
		if d := time.Since(start); d > worst {
			worst = d
		}
	}
	check(t, "streamed row update on 500 rows (worst of 50)", worst, limit(50*time.Millisecond))
}

func BenchmarkStreamedRowUpdate500(b *testing.B) {
	f := newFake(500)
	h, _ := openLarge(f)
	id := "m00499"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.Send(store.PartDelta{Kind: store.DeltaText, Data: wire.PartDeltaData{SessionID: "s1", MessageID: id, PartID: id + "-p", Delta: " tok"}})
	}
}

// ---- Requirement 17.4 ----

type countView struct{ renders atomic.Int64 }

func (c *countView) Render(_ app.Env, _, h int) []string {
	c.renders.Add(1)
	return make([]string, h)
}

func (c *countView) Key(app.Env, dialogs.Key) app.Outcome { return app.Outcome{} }
func (c *countView) Action(app.Env, keys.Action) (app.Outcome, bool) {
	return app.Outcome{}, true
}

func TestIdleSchedulesNothing(t *testing.T) {
	skipShort(t)
	cv := &countView{}
	reg := app.NewRegistry()
	reg.Route(store.RouteHome, cv)
	h := app.NewHeadless(app.Options{Registry: reg, Prefs: prefs.Default()}, 80, 24)
	h.Send(api.StreamConnMsg{State: api.StreamConnected})
	before := cv.renders.Load()
	frame := h.View()
	// One hour of heartbeats at the Core interval, both as decoded store
	// messages and as raw Event_Stream frames. Headless fires every frame
	// tick at once, so any scheduled tick would show up as a render.
	for i := 0; i < 3600/15; i++ {
		h.Send(store.ServerHeartbeat{At: int64(i)})
		h.Send(api.EventMsg{Type: "server.heartbeat", Data: json.RawMessage(`{}`)})
		h.Advance(15 * time.Second)
	}
	if got := cv.renders.Load() - before; got != 0 {
		t.Fatalf("heartbeats caused %d renders", got)
	}
	if h.View() != frame {
		t.Fatal("frame changed while idle")
	}
	t.Logf("idle: 0 renders over %d heartbeats", 2*3600/15)

	co := app.NewCoalescer(0)
	now := time.Now()
	if co.Dirty() || co.Tick(now) {
		t.Fatal("fresh coalescer must be idle")
	}
}

// ---- Requirements 17.5 and 17.6 ----

func TestLargeSession5000(t *testing.T) {
	skipShort(t)
	f := newFake(5000)
	h, _ := openLarge(f)
	if !strings.Contains(h.View(), lastText(5000)) {
		t.Fatalf("newest message not visible:\n%s", h.View())
	}

	// Scroll latency on 5,000 messages, and walk to the oldest and back.
	var worstScroll time.Duration
	scroll := func(k tea.KeyPressMsg) {
		start := time.Now()
		h.Send(k)
		if d := time.Since(start); d > worstScroll {
			worstScroll = d
		}
	}
	prev := h.View()
	scroll(key(tea.KeyPgUp, ""))
	if h.View() == prev {
		t.Fatal("page up did not change the timeline")
	}
	for i := 0; i < 800 && !strings.Contains(h.View(), "message 0:"); i++ {
		scroll(key(tea.KeyPgUp, ""))
	}
	if !strings.Contains(h.View(), "message 0:") {
		t.Fatal("never reached the oldest message")
	}
	for i := 0; i < 800 && !strings.Contains(h.View(), lastText(5000)); i++ {
		scroll(key(tea.KeyPgDown, ""))
	}
	if !strings.Contains(h.View(), lastText(5000)) {
		t.Fatal("never returned to the newest message")
	}
	check(t, "scroll key latency on 5,000 messages (worst)", worstScroll, limit(100*time.Millisecond))

	// Memory, after scroll to the oldest and back.
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	const mb = 1 << 20
	t.Logf("memory: HeapAlloc %d MB, HeapInuse %d MB, Sys %d MB", ms.HeapAlloc/mb, ms.HeapInuse/mb, ms.Sys/mb)
	memLimit := uint64(300 * mb)
	if !strict() {
		memLimit *= 3
	}
	if ms.HeapInuse > memLimit {
		t.Errorf("HeapInuse %d MB exceeds %d MB", ms.HeapInuse/mb, memLimit/mb)
	}

	// Typing latency.
	var worstType time.Duration
	for i, c := range "performance" {
		start := time.Now()
		h.Send(key(c, string(c)))
		if d := time.Since(start); d > worstType {
			worstType = d
		}
		if !strings.Contains(h.View(), "performance"[:i+1]) {
			t.Fatalf("typed text %q not shown", "performance"[:i+1])
		}
	}
	check(t, "typing latency on 5,000 messages (worst)", worstType, limit(100*time.Millisecond))
	runtime.KeepAlive(h)
}

func BenchmarkScroll5000(b *testing.B) {
	f := newFake(5000)
	h, _ := openLarge(f)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.Send(key(tea.KeyPgUp, ""))
	}
}

func BenchmarkTyping5000(b *testing.B) {
	f := newFake(5000)
	h, _ := openLarge(f)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.Send(key('a', "a"))
	}
}

// ---- Requirement 17.7 ----

func TestLoadingIndicatorKeepsComposerLive(t *testing.T) {
	skipShort(t)
	f := newFake(1000)
	h := newHeadless(f, func(r app.EffectRunner) app.EffectRunner { return dropLoads{r} })
	open(h, f)
	if strings.Contains(h.View(), session.LoadingText) {
		t.Fatal("loading indicator shown before 1 s")
	}
	h.Advance(app.SessionLoadDelay)
	h.Send(app.LoadingElapsed{SessionID: "s1"})
	if !strings.Contains(h.View(), session.LoadingText) {
		t.Fatalf("no loading indicator after 1 s:\n%s", h.View())
	}
	for _, c := range "still typing" {
		h.Send(key(c, string(c)))
	}
	if !strings.Contains(h.View(), "still typing") || !strings.Contains(h.View(), session.LoadingText) {
		t.Fatalf("composer did not accept input during loading:\n%s", h.View())
	}
	if got := h.Model().Composer().Text(); got != "still typing" {
		t.Fatalf("composer text %q", got)
	}
}
