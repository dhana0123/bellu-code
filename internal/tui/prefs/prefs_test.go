package prefs

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestPrecedenceAndWarnings(t *testing.T) {
	sec := map[string]any{"scroll_speed": 7.0, "mouse": "yes", "diff_layout": "split", "bogus": 1, "tool_output_lines": 5000}
	p, w := Load(sec, env(map[string]string{"BELLU_TUI_SCROLL_SPEED": "9", "BELLU_TUI_DIFF_LAYOUT": "wide"}))
	if p.ScrollSpeed != 9 {
		t.Errorf("env should win, got %d", p.ScrollSpeed)
	}
	if p.DiffLayout != "split" {
		t.Errorf("bad env falls back to file, got %s", p.DiffLayout)
	}
	if !p.Mouse {
		t.Errorf("wrong-type mouse should keep default")
	}
	if p.ToolOutputLines != Default().ToolOutputLines {
		t.Errorf("out-of-domain keeps default")
	}
	keys := map[string]bool{}
	for _, x := range w {
		keys[x.Key] = true
	}
	for _, k := range []string{"BELLU_TUI_DIFF_LAYOUT", "mouse", "bogus", "tool_output_lines"} {
		if !keys[k] {
			t.Errorf("missing warning for %s", k)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	p := Default()
	p.ScrollSpeed, p.Leader, p.Theme = 20, "ctrl+a", "x"
	p.Keybindings = map[string][]string{"quit": {"ctrl+q", "ctrl+d"}}
	p.Notifications = map[string]bool{"turn_done": true}
	m := Marshal(p)
	q, w := Parse(m)
	if len(w) != 0 || !reflect.DeepEqual(p, q) || !reflect.DeepEqual(m, Marshal(q)) {
		t.Fatalf("round trip failed: %v %+v", w, q)
	}
}

type fake func(ctx context.Context, p map[string]any) error

func (f fake) PatchConfig(ctx context.Context, p map[string]any) error { return f(ctx, p) }

func TestSave(t *testing.T) {
	var got map[string]any
	if err := Save(context.Background(), fake(func(_ context.Context, p map[string]any) error { got = p; return nil }), map[string]any{"mouse": false}); err != nil {
		t.Fatal(err)
	}
	if got[Section].(map[string]any)["mouse"] != false {
		t.Fatalf("bad patch %v", got)
	}
	err := Save(context.Background(), fake(func(context.Context, map[string]any) error { return errors.New("boom") }), nil)
	if !errors.Is(err, ErrNotSaved) {
		t.Fatalf("want ErrNotSaved, got %v", err)
	}
	if ErrNotSaved.Error() != "preference was not saved" {
		t.Fatal("wrong message")
	}
	_ = time.Second
}
