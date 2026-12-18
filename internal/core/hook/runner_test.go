package hook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

func TestNilRunnerFiresNothing(t *testing.T) {
	var r *Runner
	if r.Has(ToolBefore) {
		t.Fatal("nil runner has handlers")
	}
	if err := r.Fire(context.Background(), &Event{Point: ToolBefore}); err != nil {
		t.Fatal(err)
	}
	r.Logf("no panic %d", 1)
}

func TestRegistrationOrderAndUnregister(t *testing.T) {
	var r Runner
	var got []string
	add := func(name string) func() {
		return r.Register(Prompt, func(_ context.Context, ev *Event) error {
			got = append(got, name)
			ev.Prompt.Text += name
			return nil
		})
	}
	add("a")
	un := add("b")
	add("c")
	ev := &Event{Point: Prompt, Prompt: &PromptEdit{}}
	_ = r.Fire(context.Background(), ev)
	if ev.Prompt.Text != "abc" {
		t.Fatalf("text %q", ev.Prompt.Text)
	}
	un()
	un() // twice is harmless
	got = nil
	ev = &Event{Point: Prompt, Prompt: &PromptEdit{}}
	_ = r.Fire(context.Background(), ev)
	if strings.Join(got, "") != "ac" {
		t.Fatalf("after unregister: %v", got)
	}
	if r.Has(Retry) {
		t.Fatal("retry has no handler")
	}
}

func TestToolBeforeErrorStopsAndIsReturned(t *testing.T) {
	var r Runner
	ran := false
	r.Register(ToolBefore, func(context.Context, *Event) error { return errors.New("blocked by policy") })
	r.Register(ToolBefore, func(context.Context, *Event) error { ran = true; return nil })
	err := r.Fire(context.Background(), &Event{Point: ToolBefore})
	if err == nil || err.Error() != "blocked by policy" {
		t.Fatalf("err %v", err)
	}
	if ran {
		t.Fatal("handler after the failing one ran")
	}
}

func TestOtherPointsLogErrorsAndPanics(t *testing.T) {
	var logs []string
	r := Runner{Logger: func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }}
	r.Register(SessionIdle, func(context.Context, *Event) error { return errors.New("boom") })
	r.Register(SessionIdle, func(context.Context, *Event) error { panic("bad handler") })
	r.Register(SessionIdle, func(_ context.Context, ev *Event) error {
		ev.Idle.Add = append(ev.Idle.Add, IdlePrompt{Text: "next"})
		return nil
	})
	ev := &Event{Point: SessionIdle, Idle: &IdleEdit{}}
	if err := r.Fire(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if len(ev.Idle.Add) != 1 {
		t.Fatalf("last handler did not run: %+v", ev.Idle)
	}
	if len(logs) != 2 || !strings.Contains(logs[0], "boom") || !strings.Contains(logs[1], "bad handler") {
		t.Fatalf("logs %q", logs)
	}
}

func TestToolBeforePanicRejects(t *testing.T) {
	var r Runner
	r.Register(ToolBefore, func(context.Context, *Event) error { panic("oops") })
	if err := r.Fire(context.Background(), &Event{Point: ToolBefore}); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatalf("err %v", err)
	}
}

func TestConcurrentFireAndRegister(t *testing.T) {
	var r Runner
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			un := r.Register(ToolAfter, func(context.Context, *Event) error { return nil })
			un()
		}()
		go func() {
			defer wg.Done()
			s := "x"
			_ = r.Fire(context.Background(), &Event{Point: ToolAfter, Output: &s})
		}()
	}
	wg.Wait()
}

// Feature: bellu-agent-parity, Property 33: Hook verdicts
//
// For any handlers, a tool.before error rejects with the first error and
// stops later handlers; at other points every handler runs in order, errors
// are only logged, and the last permission.evaluate edit decides the effect.
//
// **Validates: Requirements 21.2, 21.3**
func TestPropertyHookVerdicts(t *testing.T) {
	effects := []string{EffectAllow, EffectAsk, EffectDeny}
	rapid.Check(t, func(rt *rapid.T) {
		p := rapid.SampledFrom(Points).Draw(rt, "point")
		n := rapid.IntRange(0, 6).Draw(rt, "n")
		fails := make([]bool, n)
		sets := make([]string, n)
		logged := 0
		r := Runner{Logger: func(string, ...any) { logged++ }}
		var ran []int
		for i := 0; i < n; i++ {
			fails[i] = rapid.Bool().Draw(rt, fmt.Sprintf("fail%d", i))
			sets[i] = rapid.SampledFrom(append([]string{""}, effects...)).Draw(rt, fmt.Sprintf("set%d", i))
			i := i
			r.Register(p, func(_ context.Context, ev *Event) error {
				ran = append(ran, i)
				if ev.Effect != nil && sets[i] != "" {
					*ev.Effect = sets[i]
				}
				if fails[i] {
					return fmt.Errorf("h%d", i)
				}
				return nil
			})
		}
		effect := EffectAsk
		ev := &Event{Point: p, Effect: &effect}
		err := r.Fire(context.Background(), ev)

		firstFail := -1
		for i, f := range fails {
			if f {
				firstFail = i
				break
			}
		}
		wantRan := n
		if p == ToolBefore && firstFail >= 0 {
			wantRan = firstFail + 1
			if err == nil || err.Error() != fmt.Sprintf("h%d", firstFail) {
				rt.Fatalf("tool.before err %v, want h%d", err, firstFail)
			}
		} else if err != nil {
			rt.Fatalf("point %s returned %v", p, err)
		}
		if len(ran) != wantRan {
			rt.Fatalf("ran %v, want %d handlers", ran, wantRan)
		}
		for i, v := range ran {
			if v != i {
				rt.Fatalf("order %v", ran)
			}
		}
		if p != ToolBefore {
			wantLogged := 0
			for _, f := range fails {
				if f {
					wantLogged++
				}
			}
			if logged != wantLogged {
				rt.Fatalf("logged %d, want %d", logged, wantLogged)
			}
		}
		want := EffectAsk
		for i := 0; i < wantRan; i++ {
			if sets[i] != "" {
				want = sets[i]
			}
		}
		if effect != want {
			rt.Fatalf("effect %q, want %q", effect, want)
		}
	})
}
