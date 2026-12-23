package agent

import (
	"context"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: reasoning-timeline-parity, Property 3: Recorded effort comes from the newest real user message
//
// For any history of user, synthetic user and assistant messages with random
// reasoning_effort values, recordedEffort returns the effort of the last
// non-synthetic user message ("" when there is none or it holds no valid
// effort), both for an in-memory history and for the same messages read back
// from a store. Store.LatestReasoningEffort returns the newest non-synthetic
// user message that has an effort, so the two agree whenever the newest real
// user message carries a valid effort (the case RecordEffort produces for
// reasoning-capable models).
//
// **Validates: Requirements 2.7**
func TestPropertyRecordedEffort(t *testing.T) {
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "p3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	st := session.NewStore(db, event.New())

	efforts := []string{"", "off", "low", "medium", "high", "bogus"}

	rapid.Check(t, func(rt *rapid.T) {
		s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
		if err != nil {
			rt.Fatal(err)
		}
		n := rapid.IntRange(0, 12).Draw(rt, "n")
		var hist []session.MessageWithParts
		for i := 0; i < n; i++ {
			kind := rapid.IntRange(0, 2).Draw(rt, "kind") // 0 user, 1 synthetic user, 2 assistant
			m := session.Message{
				ID:              session.NewMessageID(),
				SessionID:       s.ID,
				Role:            session.RoleUser,
				Synthetic:       kind == 1,
				ReasoningEffort: rapid.SampledFrom(efforts).Draw(rt, "effort"),
			}
			if kind == 2 {
				m.Role = session.RoleAssistant
				m.Outcome = session.OutcomeCompleted
			}
			if err := st.AppendMessage(ctx, m); err != nil {
				rt.Fatal(err)
			}
			hist = append(hist, session.MessageWithParts{Message: m})
		}

		// Reference model.
		want := provider.EffortNone
		lastRaw, haveReal := "", false
		storeWant := ""
		for _, h := range hist {
			m := h.Message
			if m.Role != session.RoleUser || m.Synthetic {
				continue
			}
			haveReal, lastRaw = true, m.ReasoningEffort
			want, _ = provider.ParseEffort(m.ReasoningEffort)
			if m.ReasoningEffort != "" {
				storeWant = m.ReasoningEffort
			}
		}

		if got := recordedEffort(hist); got != want {
			rt.Fatalf("recordedEffort(memory) = %q, want %q", got, want)
		}
		stored, err := st.Messages(ctx, s.ID)
		if err != nil {
			rt.Fatal(err)
		}
		if got := recordedEffort(stored); got != want {
			rt.Fatalf("recordedEffort(store) = %q, want %q", got, want)
		}
		latest, err := st.LatestReasoningEffort(ctx, s.ID)
		if err != nil {
			rt.Fatal(err)
		}
		if latest != storeWant {
			rt.Fatalf("LatestReasoningEffort = %q, want %q", latest, storeWant)
		}
		if _, valid := provider.ParseEffort(lastRaw); haveReal && valid && string(want) != latest {
			rt.Fatalf("recordedEffort %q != LatestReasoningEffort %q", want, latest)
		}
	})
}
