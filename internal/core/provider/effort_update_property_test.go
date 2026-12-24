package provider_test

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
	"pgregory.net/rapid"
)

var propEfforts = []provider.Effort{
	provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh, provider.EffortMax,
}

// oracleMarkers is an independent statement of OpenCode resolveEffortUpdates
// over set user messages: a marker sits before each set message whose effort
// differs from the previous set message; all markers are dropped when there is
// none or the last one disagrees with the requested effort.
func oracleMarkers(efforts []*provider.Effort, current provider.Effort) (before []int, vals []provider.Effort, top provider.Effort) {
	var last *provider.Effort
	for i, e := range efforts {
		if e == nil {
			continue
		}
		if last != nil && *last != *e {
			before = append(before, i)
			vals = append(vals, *e)
		}
		last = e
	}
	if len(vals) == 0 || vals[len(vals)-1] != current {
		return nil, nil, current
	}
	for _, e := range efforts {
		if e != nil {
			return before, vals, *e
		}
	}
	return nil, nil, current
}

func genEfforts(t *rapid.T) []*provider.Effort {
	n := rapid.IntRange(0, 8).Draw(t, "n")
	out := make([]*provider.Effort, n)
	for i := range out {
		if rapid.IntRange(0, 5).Draw(t, "unset") == 0 {
			continue
		}
		e := rapid.SampledFrom(propEfforts).Draw(t, "effort")
		out[i] = &e
	}
	return out
}

// BuildEffortMessages makes one user message per entry (nil = effort unset),
// with an assistant answer between turns. before maps the index of an entry
// to the index of its user message.
func BuildEffortMessages(efforts []*provider.Effort) (msgs []provider.Message, idx []int) {
	for i, e := range efforts {
		if i > 0 {
			msgs = append(msgs, provider.Message{Role: provider.RoleAssistant, Text: "answer"})
		}
		m := provider.Message{Role: provider.RoleUser, Text: "question"}
		if e != nil {
			m.Effort, m.EffortSet = *e, true
		}
		idx = append(idx, len(msgs))
		msgs = append(msgs, m)
	}
	return
}

// TestProperty9ResolveEffortUpdates checks ResolveEffortUpdates against the
// oracle. Semantics follow OpenCode (relative to the history of set user
// messages), not only the previous turn as design.md words it.
//
// Feature: opencode-parity-gaps, Property 9
// **Validates: Requirements 8.1-8.5**
func TestProperty9ResolveEffortUpdates(t *testing.T) {
	wire := func(e provider.Effort) (string, bool) { return string(e), true }
	rapid.Check(t, func(t *rapid.T) {
		efforts := genEfforts(t)
		current := rapid.SampledFrom(propEfforts).Draw(t, "current")
		msgs, idx := BuildEffortMessages(efforts)
		markers, top := provider.ResolveEffortUpdates(msgs, current, wire)
		before, vals, wantTop := oracleMarkers(efforts, current)
		if len(markers) != len(vals) {
			t.Fatalf("markers = %v, want %d (efforts %v current %s)", markers, len(vals), efforts, current)
		}
		for i, mk := range markers {
			if mk.Before != idx[before[i]] || mk.Effort != string(vals[i]) {
				t.Fatalf("marker %d = %+v, want before %d effort %s", i, mk, idx[before[i]], vals[i])
			}
			if i > 0 && mk.Effort == markers[i-1].Effort {
				t.Fatalf("marker without change: %+v after %+v", mk, markers[i-1])
			}
		}
		if top != wantTop {
			t.Fatalf("top = %s, want %s", top, wantTop)
		}
		m2, top2 := provider.ResolveEffortUpdates(msgs, current, wire)
		if !reflect.DeepEqual(markers, m2) || top != top2 {
			t.Fatal("not deterministic")
		}
		// Unchanged efforts never produce a marker.
		same := true
		for _, e := range efforts {
			if e != nil && *e != current {
				same = false
			}
		}
		if same && len(markers) != 0 {
			t.Fatalf("markers %v for unchanged efforts", markers)
		}
	})
}

// TestProperty9SupportsEffortUpdates pins the model-id rule used by the
// adapters.
//
// Feature: opencode-parity-gaps, Property 9
// **Validates: Requirements 8.1-8.5**
func TestProperty9SupportsEffortUpdates(t *testing.T) {
	for id, want := range map[string]bool{"claude-opus-5": true, "claude-sonnet-5-1": true, "claude-opus-4-1": false, "claude-sonnet-5": false} {
		if got := variant.SupportsEffortUpdates(variant.ProtoAnthropicMessages, id); got != want {
			t.Errorf("anthropic %s = %v", id, got)
		}
	}
	for id, want := range map[string]bool{"gpt-6": true, "gpt-5": false} {
		if got := variant.SupportsEffortUpdates(variant.ProtoOpenAIResponses, id); got != want {
			t.Errorf("openai %s = %v", id, got)
		}
	}
}
