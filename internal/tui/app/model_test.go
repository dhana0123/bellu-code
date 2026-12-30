package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var _ termtest.Model = (*Headless)(nil)

func key(s string) tea.KeyPressMsg {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	var mod tea.KeyMod
	if c.Ctrl {
		mod |= tea.ModCtrl
	}
	if c.Alt {
		mod |= tea.ModAlt
	}
	if c.Shift {
		mod |= tea.ModShift
	}
	switch c.Key {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape, Mod: mod}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: mod}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: mod}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: mod}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: mod}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight, Mod: mod}
	}
	r := []rune(c.Key)[0]
	if mod == 0 {
		return tea.KeyPressMsg{Code: r, Text: c.Key}
	}
	return tea.KeyPressMsg{Code: r, Mod: mod}
}

func typeText(h *Headless, s string) {
	for _, r := range s {
		h.SendAll(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func screen(h *Headless, w, ht int) string {
	return strings.Join(termtest.New(h, w, ht).Grid().Rows(), "\n")
}

// recorder is a fake view.
type recorder struct {
	forwarded []string
	actions   []keys.Action
	mice      []dialogs.Mouse
}

func (r *recorder) Render(_ Env, w, h int) []string {
	rows := make([]string, h)
	rows[0] = "recorder"
	return rows
}
func (r *recorder) Key(_ Env, k dialogs.Key) Outcome {
	r.forwarded = append(r.forwarded, k.Text)
	return Outcome{}
}
func (r *recorder) Action(_ Env, a keys.Action) (Outcome, bool) {
	switch a {
	case keys.ActAutocompletePrev, keys.ActAutocompleteNext, keys.ActAutocompleteComplete:
		return Outcome{}, false // like the views: no suggestions are shown, so the root falls back
	}
	r.actions = append(r.actions, a)
	return Outcome{}, true
}
func (r *recorder) Mouse(_ Env, m dialogs.Mouse) Outcome {
	r.mice = append(r.mice, m)
	return Outcome{}
}

func newHome(t *testing.T, o Options) (*Headless, *recorder) {
	t.Helper()
	rec := &recorder{}
	if o.Registry == nil {
		o.Registry = NewRegistry()
	}
	o.Registry.Route(store.RouteHome, rec)
	if o.Prefs.Keybindings == nil {
		o.Prefs = prefs.Default()
	}
	return NewHeadless(o, 80, 24), rec
}

func selectFactory(items ...dialogs.Item) DialogFactory {
	return func(Env, store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewSelect("Pick", items)}
	}
}

func TestHomeRendersRegisteredViewAndFooter(t *testing.T) {
	h, _ := newHome(t, Options{})
	s := screen(h, 80, 24)
	if !strings.Contains(s, "recorder") {
		t.Fatalf("view not rendered:\n%s", s)
	}
	if !strings.Contains(s, "reconnecting") {
		t.Fatalf("footer missing connection state:\n%s", s)
	}
	h.Send(api.StreamConnMsg{State: api.StreamConnected})
	if s := screen(h, 80, 24); strings.Contains(s, "reconnecting") {
		t.Fatalf("still reconnecting:\n%s", s)
	}
}

func TestUnregisteredRouteShowsPlaceholder(t *testing.T) {
	h := NewHeadless(Options{Prefs: prefs.Default()}, 80, 24)
	h.SendAll(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: "settings"}})
	if s := screen(h, 80, 24); !strings.Contains(s, "Page settings") {
		t.Fatalf("placeholder missing:\n%s", s)
	}
}

func TestSizeGateKeepsStateAndRestores(t *testing.T) {
	h, _ := newHome(t, Options{})
	h.Model().Composer().SetText("hello world")
	h.Send(sizeMsg(59, 20))
	s := screen(h, 59, 20)
	if !strings.Contains(s, "Terminal too small: 59x20") || !strings.Contains(s, "60x16") {
		t.Fatalf("no warning:\n%s", s)
	}
	h.Send(sizeMsg(80, 15))
	if s := screen(h, 80, 15); !strings.Contains(s, "80x15") {
		t.Fatalf("no warning at 80x15:\n%s", s)
	}
	h.Send(sizeMsg(60, 16))
	if s := screen(h, 60, 16); !strings.Contains(s, "recorder") || strings.Contains(s, "too small") {
		t.Fatalf("view not restored:\n%s", s)
	}
	if got := h.Model().Composer().Text(); got != "hello world" {
		t.Fatalf("composer text changed: %q", got)
	}
}

func TestResizePreservesComposerAndTimelineAnchor(t *testing.T) {
	h, _ := newHome(t, Options{})
	b := h.Model().Composer()
	b.SetText("héllo\nwörld")
	b.Left(false)
	cur := b.Cursor()
	h.Send(store.SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "s1"}}})
	h.SendAll(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	h.Send(store.MessagesLoaded{SessionID: "s1"})
	before := *h.State().Sessions["s1"]
	for _, sz := range [][2]int{{120, 40}, {40, 10}, {61, 17}, {200, 60}} {
		h.Send(sizeMsg(sz[0], sz[1]))
		if b.Text() != "héllo\nwörld" || b.Cursor() != cur {
			t.Fatalf("composer changed at %v: %q %d", sz, b.Text(), b.Cursor())
		}
		if got := h.State().Sessions["s1"].Scroll; got != before.Scroll {
			t.Fatalf("scroll changed at %v: %+v", sz, got)
		}
	}
}

func TestDialogCapturesAllKeysAndEscCloses(t *testing.T) {
	reg := NewRegistry()
	reg.Dialog(DialogPalette, selectFactory(dialogs.Item{ID: "a", Title: "Alpha"}, dialogs.Item{ID: "b", Title: "Beta"}))
	h, rec := newHome(t, Options{Registry: reg})
	h.Send(key("ctrl+p"))
	if n := len(h.State().Dialogs); n != 1 {
		t.Fatalf("dialog not open: %d", n)
	}
	if s := screen(h, 80, 24); !strings.Contains(s, "Pick") || !strings.Contains(s, "Alpha") {
		t.Fatalf("dialog not drawn:\n%s", s)
	}
	// Leader and shortcut keys must not reach the view or run actions.
	h.SendAll(key("ctrl+x"), key("ctrl+p"))
	typeText(h, "be")
	if len(rec.actions) != 0 || len(rec.forwarded) != 0 {
		t.Fatalf("view saw keys: %v %v", rec.actions, rec.forwarded)
	}
	if s := screen(h, 80, 24); strings.Contains(s, "Alpha") || !strings.Contains(s, "Beta") {
		t.Fatalf("filter not applied:\n%s", s)
	}
	h.Send(key("esc"))
	if len(h.State().Dialogs) != 0 {
		t.Fatal("esc did not close")
	}
	h.Send(key("x"))
	if len(rec.forwarded) != 1 {
		t.Fatalf("typing not forwarded after close: %v", rec.forwarded)
	}
}

func TestDialogDoneRunsCallbackAndAction(t *testing.T) {
	reg := NewRegistry()
	reg.Dialog(DialogPalette, func(Env, store.DialogState) *DialogEntry {
		return &DialogEntry{
			Dialog: dialogs.NewSelect("Palette", []dialogs.Item{{ID: string(keys.ActSidebar), Title: "Toggle sidebar"}}),
			Done: func(_ Env, r dialogs.Result) Outcome {
				if !r.Accepted {
					return Outcome{}
				}
				return Outcome{Msgs: []any{RunAction{Action: keys.Action(r.Value.(string))}}}
			},
		}
	})
	h, rec := newHome(t, Options{Registry: reg})
	h.SendAll(key("ctrl+p"), key("enter"))
	if len(h.State().Dialogs) != 0 {
		t.Fatal("dialog still open")
	}
	if len(rec.actions) != 1 || rec.actions[0] != keys.ActSidebar {
		t.Fatalf("action not run: %v", rec.actions)
	}
}

func TestUnregisteredDialogToasts(t *testing.T) {
	h, _ := newHome(t, Options{})
	h.Send(key("ctrl+p"))
	if len(h.State().Dialogs) != 0 || len(h.State().Toasts) != 1 {
		t.Fatalf("dialogs=%d toasts=%d", len(h.State().Dialogs), len(h.State().Toasts))
	}
}

func TestLeaderSequenceAndTimeout(t *testing.T) {
	// <leader>b is a Session_View chord, so the test runs in a session route.
	reg := NewRegistry()
	rec := &recorder{}
	reg.Route(store.RouteSession, rec)
	h, _ := newHome(t, Options{Registry: reg})
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s"}})
	h.Send(key("ctrl+x"))
	if strings.Contains(screen(h, 80, 24), "waiting for key") {
		t.Fatal("the footer must not show the leader wait text")
	}
	h.Send(key("b"))
	if len(rec.actions) != 1 || rec.actions[0] != keys.ActSidebar {
		t.Fatalf("leader action: %v", rec.actions)
	}
	h.Send(key("ctrl+x"))
	h.Advance(keys.LeaderTimeout + time.Millisecond)
	h.Send(key("b"))
	if len(rec.actions) != 2 || len(rec.forwarded) != 0 {
		t.Fatalf("a leader past the timeout stays pending and b completes it: actions=%v fwd=%v", rec.actions, rec.forwarded)
	}
	h.SendAll(key("ctrl+x"), key("z"))
	if len(rec.forwarded) != 0 {
		t.Fatalf("cancelled key leaked: %v", rec.forwarded)
	}
}

func TestExitAndHomeActions(t *testing.T) {
	h, _ := newHome(t, Options{})
	h.SendAll(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s"}})
	h.SendAll(RunAction{Action: keys.ActHome}) // the Chord_List of home is empty: palette only
	if h.State().Route.Kind != store.RouteHome {
		t.Fatal("home action did not navigate")
	}
	h.SendAll(key("ctrl+x"), key("q"))
	if !h.Model().Quitting() {
		t.Fatal("exit action did not quit")
	}
}

func TestGateOnlyAllowsExit(t *testing.T) {
	h, rec := newHome(t, Options{})
	h.SendAll(sizeMsg(40, 10), key("ctrl+x"), key("y"), key("a"))
	if len(rec.actions) != 0 || len(rec.forwarded) != 0 {
		t.Fatal("keys reached the view while gated")
	}
	h.SendAll(key("ctrl+x"), key("q"))
	if !h.Model().Quitting() {
		t.Fatal("exit blocked while gated")
	}
}

func TestMouseRoutingAndDisable(t *testing.T) {
	reg := NewRegistry()
	reg.Dialog(DialogPalette, selectFactory(dialogs.Item{ID: "a", Title: "Alpha"}, dialogs.Item{ID: "b", Title: "Beta"}))
	h, rec := newHome(t, Options{Registry: reg})
	h.SendAll(tea.MouseClickMsg{X: 5, Y: 3, Button: tea.MouseLeft})
	if len(rec.mice) != 1 || rec.mice[0].Y != 3 {
		t.Fatalf("view mouse: %+v", rec.mice)
	}
	h.Send(tea.MouseClickMsg{X: 5, Y: 23, Button: tea.MouseLeft}) // footer
	if len(rec.mice) != 1 {
		t.Fatal("footer click reached view")
	}
	h.Send(key("ctrl+p"))
	lay := ComputeLayout(80, 24, true, 0)
	// row 0 title, row 1 filter, row 2 Alpha, row 3 Beta
	h.SendAll(tea.MouseClickMsg{X: lay.Dialog.X + 4, Y: lay.Dialog.Y + 1 + 3, Button: tea.MouseLeft})
	if len(h.State().Dialogs) != 0 {
		t.Fatal("click on item did not choose it")
	}

	p := prefs.Default()
	p.Mouse = false
	h2, rec2 := newHome(t, Options{Prefs: p})
	h2.SendAll(tea.MouseClickMsg{X: 5, Y: 3, Button: tea.MouseLeft}, tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelDown})
	if len(rec2.mice) != 0 {
		t.Fatal("mouse not ignored when disabled")
	}
	if v := h2.Model().View(); v.MouseMode != tea.MouseModeNone {
		t.Fatal("mouse mode enabled when disabled in prefs")
	}
	if v := h.Model().View(); v.MouseMode == tea.MouseModeNone {
		t.Fatal("mouse mode off when enabled")
	}
}

// fakeAPI records calls.
type fakeAPI struct {
	msgs     map[string][]wire.MessageWithParts
	loads    []string
	patch    map[string]any
	patchErr error
}

func (f *fakeAPI) Messages(_ context.Context, id string) ([]wire.MessageWithParts, error) {
	f.loads = append(f.loads, id)
	return f.msgs[id], nil
}
func (f *fakeAPI) Permissions(context.Context) ([]wire.PermissionRequest, error) { return nil, nil }
func (f *fakeAPI) Questions(context.Context) ([]wire.QuestionRequest, error)     { return nil, nil }
func (f *fakeAPI) AllSessions(context.Context) ([]wire.SessionInfo, error) {
	return []wire.SessionInfo{{ID: "s1", Title: "One"}}, nil
}
func (f *fakeAPI) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fakeAPI) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (f *fakeAPI) PatchConfig(_ context.Context, p map[string]any) (api.Config, error) {
	f.patch = p
	return nil, f.patchErr
}

func TestEffectsRunThroughRunnerAndResultsReduce(t *testing.T) {
	fa := &fakeAPI{}
	h, _ := newHome(t, Options{Runner: &Runner{API: fa, Sleep: func(context.Context, time.Duration) error { return nil }}})
	// start loads the session list
	if got := h.State().SessionList; len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("sessions not loaded: %+v", got)
	}
	h.SendAll(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	if len(fa.loads) != 1 || fa.loads[0] != "s1" {
		t.Fatalf("messages not requested: %v", fa.loads)
	}
	if ss := h.State().Sessions["s1"]; ss == nil || ss.Loading != store.LoadLoaded {
		t.Fatalf("load result not reduced: %+v", ss)
	}
	// stream wiring: a connected event makes the reducer ask for the queues.
	h.Send(api.StreamConnMsg{State: api.StreamConnected})
	if h.State().Conn != store.ConnConnected {
		t.Fatal("stream state not applied")
	}
}

func TestToastExpiresThroughEffect(t *testing.T) {
	h, _ := newHome(t, Options{Runner: &Runner{API: &fakeAPI{}, Sleep: func(context.Context, time.Duration) error { return nil }}})
	h.SendAll(store.ToastShown{Level: store.ToastInfo, Text: "hi", At: 1})
	if n := len(h.State().Toasts); n != 0 {
		t.Fatalf("toast should have expired through the effect: %d", n)
	}
	h.SendAll(store.ToastShown{Level: store.ToastError, Text: "bad", At: 1})
	if n := len(h.State().Toasts); n != 1 {
		t.Fatalf("error toast must persist: %d", n)
	}
	// The error shows in the error card, not as a toast row.
	if s := screen(h, 80, 24); !strings.Contains(s, "x Error") || !strings.Contains(s, "bad") {
		t.Fatalf("error card not drawn:\n%s", s)
	}
}

func TestSavePrefsFailureShowsNotice(t *testing.T) {
	fa := &fakeAPI{patchErr: errors.New("boom")}
	h, _ := newHome(t, Options{Runner: &Runner{API: fa}})
	r := h.Model().runner.(*Runner)
	msgs := r.Run(context.Background(), store.NewEffect(store.EffSavePrefs, "key", "scroll_speed", "value", "5"))
	if len(msgs) != 1 {
		t.Fatalf("msgs: %v", msgs)
	}
	ts, ok := msgs[0].(store.ToastShown)
	if !ok || !strings.Contains(ts.Text, "was not saved") {
		t.Fatalf("notice: %+v", msgs[0])
	}
	if tui, _ := fa.patch["tui"].(map[string]any); tui["scroll_speed"] != float64(5) {
		t.Fatalf("patch: %v", fa.patch)
	}
}

func TestFrameCoalescing(t *testing.T) {
	m := New(Options{Prefs: prefs.Default()})
	m.apply(sizeMsg(80, 24)) // arms the first tick
	ticks := 0
	for i := 0; i < 50; i++ {
		for _, c := range m.apply(store.ToastShown{Level: store.ToastInfo, Text: "x", At: 1}) {
			if c.isTick {
				ticks++
			}
		}
	}
	if ticks != 0 {
		t.Fatalf("burst armed %d extra ticks", ticks)
	}
	m.apply(frameTick{})
	if m.Frame() == "" {
		t.Fatal("no frame after tick")
	}
	if arm := m.apply(store.ToastShown{Text: "y"}); len(arm) == 0 || !arm[len(arm)-1].isTick {
		// the toast also emits an expire effect; a tick must be among the commands
		found := false
		for _, c := range arm {
			found = found || c.isTick
		}
		if !found {
			t.Fatal("dirty state after a frame must arm a new tick")
		}
	}
}

func TestKeyOverridesAndDiagnostics(t *testing.T) {
	p := prefs.Default()
	p.Keybindings = map[string][]string{"app.nope": {"ctrl+y"}, string(keys.ActCopy): {"ctrl+q"}}
	h, rec := newHome(t, Options{Prefs: p})
	if len(h.Model().Diagnostics()) != 1 {
		t.Fatalf("diags: %v", h.Model().Diagnostics())
	}
	if len(h.State().Toasts) != 1 {
		t.Fatalf("startup warning toast missing: %d", len(h.State().Toasts))
	}
	h.Send(key("ctrl+q"))
	if len(rec.actions) != 1 || rec.actions[0] != keys.ActCopy {
		t.Fatalf("override not applied: %v", rec.actions)
	}
}

func TestComputeLayoutIsPureAndFits(t *testing.T) {
	a := ComputeLayout(100, 30, true, 2)
	if a != ComputeLayout(100, 30, true, 2) {
		t.Fatal("not deterministic")
	}
	if a.Body.H != 29 || a.Footer.Y != 29 || a.Toasts.H != 2 {
		t.Fatalf("%+v", a)
	}
	if a.Dialog.X < 0 || a.Dialog.X+a.Dialog.W > 100 || a.Dialog.Y+a.Dialog.H > a.Body.H {
		t.Fatalf("dialog outside body: %+v", a.Dialog)
	}
	if z := ComputeLayout(0, 0, true, 5); z.Dialog.W != 0 || z.Toasts.H != 0 {
		t.Fatalf("%+v", z)
	}
}

func TestEventStreamMessagesReachReducer(t *testing.T) {
	ch := make(chan any, 1)
	h, _ := newHome(t, Options{Events: ch})
	h.Send(eventIn{v: api.StreamConnMsg{State: api.StreamConnected}})
	if h.State().Conn != store.ConnConnected {
		t.Fatal("event not applied")
	}
}
