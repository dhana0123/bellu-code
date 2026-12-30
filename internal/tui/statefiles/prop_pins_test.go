package statefiles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 69: Pins round trip and order
// **Validates: Requirements 21.60, 21.61**
func TestPropPinsRoundTripAndOrder(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		dir := t.TempDir()
		p := OpenPins(dir, nil)
		var model []string // pinned ids in pinning order
		sid := func(i int) string { return "ses_" + strconv.Itoa(i) }
		for _, op := range rapid.SliceOfN(rapid.IntRange(0, 9), 0, 40).Draw(rt, "ops") {
			id := sid(op)
			i := slices.Index(model, id)
			before := p.List()
			if i < 0 {
				// pinning then unpinning restores the earlier list
				if !p.Toggle(id) || !p.Has(id) {
					rt.Fatalf("Toggle(%s) did not pin", id)
				}
				model = append(model, id)
				if !slices.Equal(p.List(), model) {
					rt.Fatalf("after pin: %v, want %v", p.List(), model)
				}
				if p.Toggle(id) || p.Has(id) {
					rt.Fatalf("second Toggle(%s) did not unpin", id)
				}
				if !slices.Equal(p.List(), before) {
					rt.Fatalf("pin then unpin: %v, want %v", p.List(), before)
				}
				p.Toggle(id) // keep it pinned, last
			} else {
				p.Toggle(id)
				model = slices.Delete(model, i, i+1)
			}
			// pinned sessions are listed in pinning order
			if !slices.Equal(p.List(), model) {
				rt.Fatalf("list %v, want %v", p.List(), model)
			}
		}
		// ids missing from the session list are dropped, the others keep their order
		exist := map[string]bool{}
		for i := 0; i < 10; i++ {
			exist[sid(i)] = rapid.Bool().Draw(rt, "exists")
		}
		var kept []string
		for _, id := range model {
			if exist[id] {
				kept = append(kept, id)
			}
		}
		dropped := p.Prune(func(id string) bool { return exist[id] })
		if dropped != (len(kept) != len(model)) {
			rt.Fatalf("Prune reported %v for %v -> %v", dropped, model, kept)
		}
		if got := p.List(); !slices.Equal(got, kept) && (len(got) != 0 || len(kept) != 0) {
			rt.Fatalf("after Prune: %v, want %v", got, kept)
		}
		// serializing then parsing pins.json yields an equal list
		b, err := os.ReadFile(filepath.Join(dir, "tui", filePins))
		if err != nil && len(model) > 0 {
			rt.Fatalf("pins.json: %v", err)
		}
		if err == nil {
			var parsed []string
			if json.Unmarshal(b, &parsed) != nil || !slices.Equal(parsed, p.List()) && len(parsed)+len(p.List()) > 0 {
				rt.Fatalf("pins.json holds %q, want %v", b, p.List())
			}
		}
		if got := OpenPins(dir, nil).List(); !slices.Equal(got, p.List()) && len(got)+len(p.List()) > 0 {
			rt.Fatalf("reopened %v, want %v", got, p.List())
		}
	})
}
