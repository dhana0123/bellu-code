package app

import (
	"strings"
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// resetExtRegistries empties every app extension registry for one test.
func resetExtRegistries(t *testing.T) {
	t.Helper()
	ext.mu.Lock()
	h, ms := ext.handlers, ext.msgs
	ext.handlers, ext.msgs = map[keys.Action]Handler{}, nil
	ext.mu.Unlock()
	strips.mu.Lock()
	s := strips.list
	strips.list = nil
	strips.mu.Unlock()
	overlay.mu.Lock()
	o := overlay.list
	overlay.list = nil
	overlay.mu.Unlock()
	hits.mu.Lock()
	hr := hits.list
	hits.list = nil
	hits.mu.Unlock()
	t.Cleanup(func() {
		ext.mu.Lock()
		ext.handlers, ext.msgs = h, ms
		ext.mu.Unlock()
		strips.mu.Lock()
		strips.list = s
		strips.mu.Unlock()
		overlay.mu.Lock()
		overlay.list = o
		overlay.mu.Unlock()
		hits.mu.Lock()
		hits.list = hr
		hits.mu.Unlock()
	})
}

func expectPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: expected a panic", name)
		}
	}()
	f()
}

type extPing struct{}

func TestRegisterHandlersRunsAction(t *testing.T) {
	resetExtRegistries(t)
	var got keys.Action
	RegisterHandlers(map[keys.Action]Handler{"x.act": func(_ *Model, _ Env, a keys.Action) Outcome {
		got = a
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: "ext ran"}}}
	}})
	h, rec := newHome(t, Options{})
	h.SendAll(RunAction{Action: "x.act"})
	if got != "x.act" || len(rec.actions) != 0 {
		t.Fatalf("handler=%q view actions=%v", got, rec.actions)
	}
	if s := screen(h, 80, 24); !strings.Contains(s, "ext ran") {
		t.Fatalf("toast missing:\n%s", s)
	}
	expectPanic(t, "dup", func() {
		RegisterHandlers(map[keys.Action]Handler{"x.act": func(*Model, Env, keys.Action) Outcome { return Outcome{} }})
	})
	expectPanic(t, "nil", func() { RegisterHandlers(map[keys.Action]Handler{"x.nil": nil}) })
}

func TestRegisterMsgHandlerOrderAndConsume(t *testing.T) {
	resetExtRegistries(t)
	var order []string
	mk := func(n string, consume bool) MsgHandler {
		return func(_ *Model, _ Env, msg any) (Outcome, bool) {
			if _, ok := msg.(extPing); !ok {
				return Outcome{}, false
			}
			order = append(order, n)
			return Outcome{}, consume
		}
	}
	RegisterMsgHandler("b", 1, mk("b", false))
	RegisterMsgHandler("c", 1, mk("c", true))
	RegisterMsgHandler("a", 2, mk("a", true))
	h, _ := newHome(t, Options{})
	h.SendAll(extPing{})
	if strings.Join(order, "") != "bc" {
		t.Fatalf("order %v", order)
	}
	expectPanic(t, "dup", func() { RegisterMsgHandler("a", 0, mk("a", false)) })
	expectPanic(t, "nil", func() { RegisterMsgHandler("n", 0, nil) })
}

var ext21DialogOnce sync.Once

func TestInstallExtDialogsKeepsBuiltIns(t *testing.T) {
	reg := NewRegistry()
	reg.Dialog("x.builtin", func(Env, store.DialogState) *DialogEntry { return nil })
	ext21DialogOnce.Do(func() {
		dialogs.Register("x.ext21test", func(dialogs.Env, store.DialogState) *dialogs.Entry {
			return &dialogs.Entry{Dialog: dialogs.NewSelect("T", nil)}
		})
	})
	// Not removed afterwards: dialogs has no unregister; the kind is unique to this test.
	reg.installExt()
	if _, ok := reg.dialog("x.ext21test"); !ok {
		t.Fatal("ext dialog not installed")
	}
	if f, _ := reg.dialog("x.builtin"); f == nil {
		t.Fatal("built-in lost")
	}
}
