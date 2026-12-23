package agent_test

import (
	"context"
	"encoding/json"
	"iter"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// blockingScriptProvider streams parts, then blocks until the turn is
// aborted. started is closed once every part has been consumed.
type blockingScriptProvider struct {
	parts   []provider.Part
	started chan struct{}
}

func (blockingScriptProvider) ID() string             { return "fake" }
func (blockingScriptProvider) NeedsCredentials() bool { return false }
func (b blockingScriptProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		for _, p := range b.parts {
			if !yield(p, nil) {
				return
			}
		}
		close(b.started)
		<-ctx.Done()
		yield(nil, ctx.Err())
	}
}

// wantReasoning is the expected stored reasoning part of one block.
type wantReasoning struct {
	deltas   []string // non-empty deltas, in order
	sig      string
	redacted bool
	data     string
}

func (w wantReasoning) text() string { return strings.Join(w.deltas, "") }

// genReasoningStream draws a step's provider parts and the reasoning parts
// they must store. A thinking block that never ends is only followed by a
// non-reasoning part (or the end of the stream): two unended blocks in a
// row are one block on the wire.
func genReasoningStream(t *rapid.T) ([]provider.Part, []wantReasoning, bool) {
	var (
		parts    []provider.Part
		want     []wantReasoning
		openPrev bool // the previous item was an unended thinking block
		calls    int
	)
	n := rapid.IntRange(0, 8).Draw(t, "items")
	for i := 0; i < n; i++ {
		kinds := []string{"thinking", "redacted", "text", "tool"}
		if openPrev {
			kinds = kinds[1:]
		}
		kind := rapid.SampledFrom(kinds).Draw(t, "kind")
		openPrev = false
		switch kind {
		case "thinking":
			var w wantReasoning
			for _, d := range rapid.SliceOfN(rapid.StringMatching(`[a-z é\n]{0,6}`), 0, 4).Draw(t, "deltas") {
				parts = append(parts, provider.ReasoningDelta{Text: d})
				if d != "" {
					w.deltas = append(w.deltas, d)
				}
			}
			ended := rapid.Bool().Draw(t, "ended")
			if ended {
				w.sig = rapid.SampledFrom([]string{"", "SIG-" + rapid.StringMatching(`[A-Za-z0-9]{1,10}`).Draw(t, "sig")}).Draw(t, "signature")
				parts = append(parts, provider.ReasoningEnd{Signature: w.sig})
			} else {
				openPrev = true
			}
			if len(w.deltas) > 0 || w.sig != "" {
				want = append(want, w)
			}
		case "redacted":
			data := "RED-" + rapid.StringMatching(`[A-Za-z0-9+/=]{1,12}`).Draw(t, "data")
			parts = append(parts, provider.RedactedReasoning{Data: data})
			want = append(want, wantReasoning{redacted: true, data: data})
		case "text":
			parts = append(parts, provider.TextDelta{Text: rapid.StringMatching(`[a-z ]{1,6}`).Draw(t, "text")})
		case "tool":
			calls++
			parts = append(parts, provider.ToolCall{ID: "c" + string(rune('0'+calls)), Name: "read", Arguments: []byte(`{}`)})
		}
	}
	return parts, want, calls > 0
}

// Feature: reasoning-timeline-parity, Property 8: One stored Reasoning_Part per thinking block
//
// **Validates: Requirements 4.7, 5.3, 5.5, 5.8, 5.9, 7.1, 7.2**
func TestReasoningProperty8OnePartPerThinkingBlock(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		parts, want, hasCalls := genReasoningStream(t)
		ending := rapid.SampledFrom([]string{"finish", "error", "abort"}).Draw(t, "ending")

		var run func() ([]event.Event, *session.Store, string)
		switch ending {
		case "abort":
			b := blockingScriptProvider{parts: parts, started: make(chan struct{})}
			run = func() ([]event.Event, *session.Store, string) {
				rn, st, bus, sid := setup(tt, b)
				sub := bus.Subscribe()
				defer sub.Close()
				if _, err := rn.Start(context.Background(), prompt()); err != nil {
					t.Fatal(err)
				}
				select {
				case <-b.started:
				case <-time.After(5 * time.Second):
					t.Fatal("stream never finished its parts")
				}
				rn.Interrupt()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := rn.Wait(ctx); err != nil {
					t.Fatal(err)
				}
				return drain(tt, sub), st, sid
			}
		default:
			turn := fake.Turn{Parts: parts}
			if ending == "error" {
				turn.Err = provider.NewError(fake.ID, "", 401, provider.KindAuth, "bad key")
			} else {
				reason := provider.FinishStop
				if hasCalls {
					reason = provider.FinishToolCalls
				}
				turn.Parts = append(append([]provider.Part(nil), parts...), provider.Finish{Reason: reason})
			}
			// A follow-up step after tool calls streams text only.
			p := fake.New(turn, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}})
			run = func() ([]event.Event, *session.Store, string) {
				rn, st, bus, sid := setup(tt, p)
				sub := bus.Subscribe()
				defer sub.Close()
				if _, err := rn.Start(context.Background(), prompt()); err != nil {
					t.Fatal(err)
				}
				evs := drain(tt, sub)
				waitIdle(tt, rn)
				return evs, st, sid
			}
		}
		evs, st, sid := run()

		stored, data := reasoningParts(tt, st, sid)
		if len(stored) != len(want) {
			t.Fatalf("stored %d reasoning parts, want %d: %+v", len(stored), len(want), data)
		}
		type delta struct{ id, text string }
		var wantDeltas []delta
		for i, w := range want {
			d, sec := data[i], stored[i].Secret
			var sig, red string
			if sec != nil {
				sig, red = sec.Signature, sec.RedactedData
			}
			if d.Start == nil || d.End == nil || *d.End < *d.Start {
				t.Fatalf("part %d times: %s", i, stored[i].Data)
			}
			if w.redacted {
				if d.Text != "" || !d.Redacted || red != w.data || sig != "" || *d.Start != *d.End {
					t.Fatalf("redacted part %d: data %s secret %+v, want data %q", i, stored[i].Data, sec, w.data)
				}
				continue
			}
			if d.Text != w.text() || d.Redacted || sig != w.sig || red != "" {
				t.Fatalf("part %d: data %s secret %+v, want text %q sig %q", i, stored[i].Data, sec, w.text(), w.sig)
			}
			for _, x := range w.deltas {
				wantDeltas = append(wantDeltas, delta{stored[i].ID, x})
			}
		}

		var got []delta
		firstUpdate := map[string]int{}
		firstDelta := map[string]int{}
		for i, ev := range evs {
			switch ev.Type {
			case event.TypeReasoningDelta:
				var d struct {
					PartID string `json:"part_id"`
					Delta  string `json:"delta"`
				}
				if err := json.Unmarshal(ev.Data, &d); err != nil {
					t.Fatal(err)
				}
				got = append(got, delta{d.PartID, d.Delta})
				if _, ok := firstDelta[d.PartID]; !ok {
					firstDelta[d.PartID] = i
				}
			case event.TypeMessagePartUpdate:
				var d struct {
					Part session.Part `json:"part"`
				}
				if err := json.Unmarshal(ev.Data, &d); err != nil {
					t.Fatal(err)
				}
				if _, ok := firstUpdate[d.Part.ID]; !ok {
					firstUpdate[d.Part.ID] = i
				}
			}
		}
		if len(got) != len(wantDeltas) {
			t.Fatalf("reasoning.delta events %+v, want %+v", got, wantDeltas)
		}
		for i := range got {
			if got[i] != wantDeltas[i] {
				t.Fatalf("reasoning.delta %d = %+v, want %+v", i, got[i], wantDeltas[i])
			}
		}
		for id, di := range firstDelta {
			ui, ok := firstUpdate[id]
			if !ok || ui > di {
				t.Fatalf("part %s: first message.part.updated at %d (seen %v), first reasoning.delta at %d", id, ui, ok, di)
			}
		}
	})
}
