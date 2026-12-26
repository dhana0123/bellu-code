package main

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// A leader sequence bound in the global context must not also be bound in
// the home or session context. The view context wins, so the global action
// would be unreachable on that view.
func TestTUILeaderSequencesAreNotShadowed(t *testing.T) {
	type use struct {
		action keys.Action
		ctx    keys.Context
	}
	seen := map[string][]use{}
	for _, b := range keys.Defaults() {
		if b.Ctx != keys.CtxGlobal && b.Ctx != keys.CtxHome && b.Ctx != keys.CtxSession {
			continue
		}
		for _, q := range b.Seqs {
			if !q.Leader {
				continue
			}
			seen[q.String()] = append(seen[q.String()], use{b.Action, b.Ctx})
		}
	}
	for seq, uses := range seen {
		global := false
		for _, u := range uses {
			if u.ctx == keys.CtxGlobal {
				global = true
			}
		}
		if global && len(uses) > 1 {
			t.Errorf("%s is bound more than once with a global binding: %v", seq, uses)
		}
	}
}
