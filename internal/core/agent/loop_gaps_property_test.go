package agent_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: opencode-parity-gaps, Property 6: Empty-response streak
//
// For any sequence of turns (empty stop, non-empty text, tool call), the
// turn fails with the empty-response error iff the model returns
// MaxEmptyInRow empty responses in a row before the sequence ends; the
// number of model calls matches the oracle.
//
// **Validates: Requirements 5.1, 5.2, 5.3**
func TestOpencodeParityProperty6EmptyStreak(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		// 0 = empty stop, 1 = non-empty text, 2 = tool call (unknown tool,
		// so the loop continues with a result turn).
		kinds := rapid.SliceOfN(rapid.IntRange(0, 2), 0, 8).Draw(t, "kinds")
		var turns []fake.Turn
		for _, k := range kinds {
			switch k {
			case 0:
				turns = append(turns, fake.Ended(provider.FinishStop, ""))
			case 1:
				turns = append(turns, fake.Ended(provider.FinishStop, "text"))
			default:
				turns = append(turns, fake.Turn{Parts: []provider.Part{
					provider.ToolCall{ID: "c", Name: "nope", Arguments: []byte(`{}`)},
					provider.Finish{Reason: provider.FinishToolCalls},
				}})
			}
		}
		// A final non-empty reply ends the turn when nothing failed it.
		turns = append(turns, fake.Ended(provider.FinishStop, "end"))

		// Oracle.
		calls, row, fails := 0, 0, false
		for _, k := range append(append([]int(nil), kinds...), 1) {
			calls++
			if k == 0 {
				row++
				if row >= agent.MaxEmptyInRow {
					fails = true
					break
				}
				continue
			}
			row = 0
			if k == 1 {
				break // a non-empty text reply with stop ends the turn
			}
		}

		p := fake.New(turns...)
		r, _, bus, _ := retryRunner(tt, p, nil, &fakeClock{})
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			t.Fatal(err)
		}
		_ = r.Wait(context.Background())

		if got := len(p.Requests()); got != calls {
			t.Fatalf("kinds=%v: model calls %d, want %d", kinds, got, calls)
		}
		errs := count(bus, event.TypeSessionError)
		if fails {
			if errs != 1 {
				t.Fatalf("kinds=%v: want one session error, got %d", kinds, errs)
			}
		} else if errs != 0 {
			t.Fatalf("kinds=%v: unexpected session error", kinds)
		}
	})
}

// Feature: opencode-parity-gaps, Property 14: Media recovery is bounded and non-destructive
//
// **Validates: Requirements 13.1, 13.2, 13.3, 13.4**
func TestOpencodeParityProperty14MediaRecovery(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 10).Draw(t, "images")
		k := rapid.IntRange(0, 6).Draw(t, "mediaErrors")
		var turns []fake.Turn
		for i := 0; i < k; i++ {
			turns = append(turns, mediaErr())
		}
		turns = append(turns, say("done"))
		p := fake.New(turns...)
		r, st, _, sid := setup(tt, p)
		if _, err := r.Start(context.Background(), imagePrompt(n)); err != nil {
			t.Fatal(err)
		}
		waitIdle(tt, r)

		// Oracle: each media error is recovered while the request still
		// holds an image and the turn has recoveries left; otherwise it is
		// final.
		want, imgs := 1, n
		for rec := 0; rec < k; rec++ {
			if imgs == 0 || rec >= MaxRecov() {
				break
			}
			if rec >= MaxRecov()-1 {
				imgs = 0
			} else {
				imgs /= 2
			}
			want++
		}
		counts := imageCounts(p)
		if len(counts) != want || len(counts) > agent.MaxMediaRecoveries+1 {
			t.Fatalf("n=%d k=%d: counts %v, want %d calls", n, k, counts, want)
		}
		if len(counts) > 0 && counts[0] != n {
			t.Fatalf("first request holds %d images, want %d", counts[0], n)
		}
		for i := 1; i < len(counts); i++ {
			if counts[i] > counts[i-1] {
				t.Fatalf("n=%d k=%d: counts grew %v", n, k, counts)
			}
		}
		msgs, err := st.Messages(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		stored := 0
		for _, m := range msgs {
			for _, part := range m.Parts {
				if part.Type == session.PartAttachment {
					stored++
				}
			}
		}
		if stored != n {
			t.Fatalf("n=%d k=%d: stored attachments %d", n, k, stored)
		}
	})
}

// MaxRecov is the recovery bound under test.
func MaxRecov() int { return agent.MaxMediaRecoveries }

// Feature: opencode-parity-gaps, Property 14: Media recovery is bounded and non-destructive
//
// ShrinkMedia and LimitMedia copy, never touch their input, never add
// images, and add one note per removed image.
//
// **Validates: Requirements 13.1, 13.2, 13.3, 13.4**
func TestOpencodeParityProperty14MediaRecoveryPure(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		nMsgs := rapid.IntRange(0, 5).Draw(t, "messages")
		var msgs []provider.Message
		total := 0
		for i := 0; i < nMsgs; i++ {
			m := provider.Message{Role: provider.RoleUser, Text: rapid.SampledFrom([]string{"", "hello"}).Draw(t, "text")}
			ni := rapid.IntRange(0, 3).Draw(t, "imgs")
			nt := rapid.IntRange(0, 3).Draw(t, "toolImgs")
			for j := 0; j < ni; j++ {
				m.Images = append(m.Images, provider.Image{MediaType: "image/png", Data: []byte{byte(total + 1)}})
				total++
			}
			for j := 0; j < nt; j++ {
				m.ToolImages = append(m.ToolImages, provider.Image{MediaType: "image/jpeg", Data: []byte{byte(total + 1)}})
				total++
			}
			msgs = append(msgs, m)
		}
		var snapshot []provider.Message
		if msgs != nil {
			snapshot = make([]provider.Message, len(msgs))
		}
		for i, m := range msgs {
			m.Images = append([]provider.Image(nil), m.Images...)
			m.ToolImages = append([]provider.Image(nil), m.ToolImages...)
			snapshot[i] = m
		}
		notes := func(ms []provider.Message) int {
			c := 0
			for _, m := range ms {
				c += strings.Count(m.Text, "was removed")
			}
			return c
		}

		keep := rapid.IntRange(0, total+2).Draw(t, "keep")
		out := agent.LimitMedia(msgs, keep)
		wantKept := total
		if keep < total {
			wantKept = keep
		}
		if len(out) != len(msgs) || agent.CountMedia(out) != wantKept || notes(out) != total-wantKept {
			t.Fatalf("LimitMedia keep=%d total=%d: msgs %d kept %d notes %d", keep, total, len(out), agent.CountMedia(out), notes(out))
		}

		step := rapid.IntRange(0, 5).Draw(t, "step")
		sh, ok := agent.ShrinkMedia(msgs, step)
		if ok != (total > 0) {
			t.Fatalf("ShrinkMedia ok=%v total=%d", ok, total)
		}
		after := agent.CountMedia(sh)
		if after > total || notes(sh) != total-after {
			t.Fatalf("ShrinkMedia step=%d total=%d after=%d notes=%d", step, total, after, notes(sh))
		}
		if ok && step >= agent.MaxMediaRecoveries-1 && after != 0 {
			t.Fatalf("step %d must drop every image, kept %d", step, after)
		}
		if !reflect.DeepEqual(msgs, snapshot) {
			t.Fatal("input messages were modified")
		}
	})
}
