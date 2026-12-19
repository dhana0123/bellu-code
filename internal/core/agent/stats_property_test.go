package agent_test

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: skills-mcp-context-composer-parity, Property 23: Session stats are a pure fold over its messages
//
// **Validates: Requirements 15.2, 15.3, 15.4**
func TestProperty23SessionStatsPureFold(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		optInt := rapid.Custom(func(t *rapid.T) *int64 {
			if rapid.Bool().Draw(t, "absent") {
				return nil
			}
			v := rapid.Int64Range(0, 1_000_000).Draw(t, "v")
			return &v
		})
		sess := session.Session{TimeCreated: rapid.Int64Range(0, 1_000_000).Draw(t, "created")}
		n := rapid.IntRange(0, 12).Draw(t, "n")
		var msgs []session.MessageWithParts
		var want agent.SessionStats
		want.Created, want.LastActivity = sess.TimeCreated, sess.TimeCreated
		var cost float64
		for i := 0; i < n; i++ {
			m := session.Message{
				Role:             rapid.SampledFrom([]string{session.RoleUser, session.RoleAssistant}).Draw(t, "role"),
				TimeCreated:      rapid.Int64Range(0, 2_000_000).Draw(t, "tc"),
				TokensInput:      optInt.Draw(t, "in"),
				TokensOutput:     optInt.Draw(t, "out"),
				TokensCacheRead:  optInt.Draw(t, "cr"),
				TokensCacheWrite: optInt.Draw(t, "cw"),
				TokensReasoning:  optInt.Draw(t, "re"),
				TimeCompleted:    optInt.Draw(t, "done"),
			}
			if !rapid.Bool().Draw(t, "noCost") {
				c := float64(rapid.IntRange(0, 10000).Draw(t, "c")) / 100
				m.Cost = &c
			}
			msgs = append(msgs, session.MessageWithParts{Message: m})
			if i == 0 {
				want.LastActivity = 0
			}
			if m.TimeCreated > want.LastActivity {
				want.LastActivity = m.TimeCreated
			}
			if m.TimeCompleted != nil && *m.TimeCompleted > want.LastActivity {
				want.LastActivity = *m.TimeCompleted
			}
			if m.Role == session.RoleUser {
				want.UserMessages++
				continue
			}
			want.AssistantMessages++
			for _, p := range []struct {
				dst *int64
				v   *int64
			}{{&want.Input, m.TokensInput}, {&want.Output, m.TokensOutput}, {&want.CacheRead, m.TokensCacheRead},
				{&want.CacheWrite, m.TokensCacheWrite}, {&want.Reasoning, m.TokensReasoning}} {
				if p.v != nil {
					*p.dst += *p.v
				}
			}
			if m.Cost != nil {
				cost += *m.Cost
			}
		}
		got := agent.Stats(msgs, sess)
		if math.Abs(got.Cost-cost) > 1e-6 {
			t.Fatalf("cost = %v, want %v", got.Cost, cost)
		}
		got.Cost = 0
		if got != want {
			t.Fatalf("Stats = %+v, want %+v", got, want)
		}
	})
}
