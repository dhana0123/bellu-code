package main

import (
	"context"
	"io"
	"strconv"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
)

// registerAttention adds the handlers of the attention effects to runner
// (Requirements 21.154, 21.156 and 21.157): the sound of an event, played with
// the platform player or replaced by the terminal bell, and one bell per
// request. Both write to out in one call so they never split a frame.
func registerAttention(runner *app.Runner, player term.SoundPlayer, out io.Writer) {
	if runner.Custom == nil {
		runner.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	runner.Custom[store.EffSound] = func(_ context.Context, e store.Effect) []any {
		vol, err := strconv.ParseFloat(e.Args["volume"], 64)
		if err != nil {
			vol = 0.5
		}
		player.Play(e.Args["event"], vol)
		return nil
	}
	var mu sync.Mutex
	rung := map[string]bool{}
	runner.Custom[store.EffBell] = func(_ context.Context, e store.Effect) []any {
		id := e.Args["id"]
		mu.Lock()
		again := id != "" && rung[id]
		if id != "" {
			rung[id] = true
		}
		mu.Unlock()
		if !again {
			_ = term.Bell(out)
		}
		return nil
	}
}
