package app_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
)

// queueCore is a Core whose inbox moves and cancels items.
type queueCore struct {
	*fakeCore
	mu2       sync.Mutex
	items     []api.InboxItem
	ops       []string
	moveErr   error
	cancelErr error
}

func (q *queueCore) Inbox(context.Context, string) ([]api.InboxItem, error) {
	q.mu2.Lock()
	defer q.mu2.Unlock()
	return append([]api.InboxItem(nil), q.items...), nil
}

func (q *queueCore) InboxMove(_ context.Context, _, id, dir string) (api.InboxItem, error) {
	q.mu2.Lock()
	defer q.mu2.Unlock()
	q.ops = append(q.ops, "move "+id+" "+dir)
	if q.moveErr != nil {
		return api.InboxItem{}, q.moveErr
	}
	for i := range q.items {
		j := i - 1
		if dir == "down" {
			j = i + 1
		}
		if q.items[i].ID == id && j >= 0 && j < len(q.items) {
			q.items[i].Seq, q.items[j].Seq = q.items[j].Seq, q.items[i].Seq
			q.items[i], q.items[j] = q.items[j], q.items[i]
			break
		}
	}
	return api.InboxItem{ID: id}, nil
}

func (q *queueCore) InboxCancel(_ context.Context, _, id string) error {
	q.mu2.Lock()
	defer q.mu2.Unlock()
	q.ops = append(q.ops, "cancel "+id)
	if q.cancelErr != nil {
		return q.cancelErr
	}
	for i := range q.items {
		if q.items[i].ID == id {
			q.items = append(q.items[:i], q.items[i+1:]...)
			break
		}
	}
	return nil
}

func newQueueCore() *queueCore {
	q := &queueCore{fakeCore: &fakeCore{}}
	for i, n := range []string{"alpha", "beta", "gamma"} {
		q.items = append(q.items, api.InboxItem{ID: "i" + n, Seq: int64(i + 1), Kind: "prompt", Delivery: "queue", Status: "pending", Text: n})
	}
	return q
}

func queueHarness(t *testing.T, c *queueCore) *app.Headless {
	t.Helper()
	reg := app.NewRegistry()
	session.Register(reg, session.Deps{Profile: theme.Profile{NoColor: true}})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterPanels(reg, app.Panels{Profile: theme.Profile{NoColor: true}})
	runner := &app.Runner{API: c}
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: c})
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default()}, 100, 30)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	return h
}

func altKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: tea.ModAlt} }

func order(f string) string {
	var out []string
	for _, l := range strings.Split(f, "\n") {
		for _, n := range []string{"alpha", "beta", "gamma"} {
			if strings.Contains(l, ". "+n+"  [queue]") {
				out = append(out, n)
			}
		}
	}
	return strings.Join(out, ",")
}

func TestQueuePanelMovesAndCancelsThroughTheCore(t *testing.T) {
	c := newQueueCore()
	h := queueHarness(t, c)
	openFromPalette(h, keys.ActPanelQueue)
	if got := order(frame(h)); got != "alpha,beta,gamma" {
		t.Fatalf("initial order %q\n%s", got, frame(h))
	}
	press(h, "down")
	h.Send(altKey(tea.KeyUp)) // beta up
	if got := order(frame(h)); got != "beta,alpha,gamma" {
		t.Fatalf("after move up: %q\n%s", got, frame(h))
	}
	h.Send(altKey(tea.KeyUp)) // beta is first now: no request
	press(h, "x", "y")        // cancel the item under the cursor
	if got := order(frame(h)); got != "alpha,gamma" {
		t.Fatalf("after cancel: %q\n%s", got, frame(h))
	}
	want := []string{"move ibeta up", "cancel ibeta"}
	if got := strings.Join(c.ops, ";"); got != strings.Join(want, ";") {
		t.Fatalf("Core calls %q, want %q", got, want)
	}
}

func TestQueuePanelErrorsKeepTheListAndToast(t *testing.T) {
	c := newQueueCore()
	c.moveErr = errors.New("inbox is busy")
	h := queueHarness(t, c)
	openFromPalette(h, keys.ActPanelQueue)
	press(h, "down")
	h.Send(altKey(tea.KeyDown))
	f := frame(h)
	// The panel shows the error on its line; the error card waits until the
	// panel closes, and the error stays in the toast list.
	if order(f) != "alpha,beta,gamma" || !strings.Contains(f, "inbox is busy") {
		t.Fatalf("list or error line wrong:\n%s", f)
	}
	if ts := h.State().Toasts; len(ts) == 0 || !strings.Contains(ts[len(ts)-1].Text, "inbox is busy") {
		t.Fatalf("toasts %+v", ts)
	}
}

func TestQueuePanelRefreshesAfterAnAlreadySentItem(t *testing.T) {
	c := newQueueCore()
	c.cancelErr = &api.APIError{Status: http.StatusConflict, Message: "item already sent"}
	h := queueHarness(t, c)
	openFromPalette(h, keys.ActPanelQueue)
	c.mu2.Lock()
	c.items = c.items[1:] // the Core sent alpha meanwhile
	c.mu2.Unlock()
	press(h, "x", "y")
	f := frame(h)
	if order(f) != "beta,gamma" || !strings.Contains(f, "item already sent") {
		t.Fatalf("not refreshed:\n%s", f)
	}
}

func TestQueueEffectsWithoutManagerReportAnError(t *testing.T) {
	e := &app.PanelEffects{API: &fakeCore{}}
	r := &app.Runner{}
	app.RegisterPanelEffects(r, e)
	msgs := r.Custom[panels.EffQueueMove](context.Background(), store.NewEffect(panels.EffQueueMove, "session_id", "s1", "item_id", "x", "dir", "up"))
	var res panels.QueueResult
	var toast bool
	for _, m := range msgs {
		switch v := m.(type) {
		case panels.QueueResult:
			res = v
		case dialogs.ToastReq:
			toast = v.Level == store.ToastError
		}
	}
	if res.Err == "" || !toast {
		t.Fatalf("messages %+v", msgs)
	}
}
