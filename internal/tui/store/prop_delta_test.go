package store

import (
	"encoding/json"
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// dlPart builds a full text or reasoning part carrying text.
func dlPart(id, typ string, ord int, text string) wire.Part {
	d, _ := json.Marshal(map[string]string{"text": text})
	return wire.Part{ID: id, MessageID: "m1", SessionID: "s1", Ordinal: ord, Type: typ, Data: d}
}

func dlPartText(s State, id string) (string, bool) {
	m := s.Sessions["s1"].Messages["m1"]
	if m == nil {
		return "", false
	}
	for _, p := range m.Parts {
		if p.Part.ID == id {
			return p.Part.Text(), true
		}
	}
	return "", false
}

// Feature: bellu-code-tui, Property 11: Streamed deltas concatenate in arrival order
// **Validates: Requirements 4.4**
func TestPropDeltaConcatenation(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		const nParts = 3
		kinds := make([]DeltaKind, nParts)
		for i := range kinds {
			kinds[i] = rapid.SampledFrom([]DeltaKind{DeltaText, DeltaReasoning}).Draw(rt, "kind")
		}
		want := map[string]string{}
		s := openState("s1")
		steps := rapid.IntRange(1, 40).Draw(rt, "steps")
		for n := 0; n < steps; n++ {
			i := rapid.IntRange(0, nParts-1).Draw(rt, "part")
			id := fmt.Sprintf("p%d", i)
			typ := wire.PartText
			if kinds[i] == DeltaReasoning {
				typ = wire.PartReasoning
			}
			_, exists := dlPartText(s, id)
			if exists && rapid.IntRange(0, 5).Draw(rt, "full") == 0 {
				// A Core commit holds a prefix of the text streamed so far
				// (it may run behind the deltas received); it never drops text.
				r := []rune(want[id])
				cut := rapid.IntRange(0, len(r)).Draw(rt, "commit length")
				s, _ = Reduce(s, PartUpdated{Data: wire.PartUpdatedData{Part: dlPart(id, typ, i, string(r[:cut]))}})
				continue
			}
			delta := rapid.String().Draw(rt, "delta")
			if !exists && delta != "" && rapid.Bool().Draw(rt, "commit first") {
				// The Core commits a new part on its first append, before
				// the first delta, so the commit already holds that delta.
				s, _ = Reduce(s, PartUpdated{Data: wire.PartUpdatedData{Part: dlPart(id, typ, i, delta)}})
			}
			s, _ = Reduce(s, PartDelta{Kind: kinds[i], Data: wire.PartDeltaData{
				SessionID: "s1", MessageID: "m1", PartID: id, Delta: delta}})
			want[id] += delta
		}
		for id, w := range want {
			got, ok := dlPartText(s, id)
			if !ok || got != w {
				rt.Fatalf("part %s: got %q want %q", id, got, w)
			}
		}
	})
}
