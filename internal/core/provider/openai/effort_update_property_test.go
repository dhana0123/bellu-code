package openai

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"pgregory.net/rapid"
)

var propEfforts = []provider.Effort{
	provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh, provider.EffortMax,
}

// wireOf is the Responses wire value of an effort on GPT-6: max is sent as
// xhigh, so a change between the two is not a change on the wire.
func wireOf(e provider.Effort) provider.Effort {
	if e == provider.EffortMax {
		return provider.EffortXHigh
	}
	return e
}

// oracleCount is an independent count of the markers OpenCode
// resolveEffortUpdates yields over set user messages: one per change between
// consecutive set efforts, none when there is no change or the last changed
// effort differs from current.
func oracleCount(efforts []*provider.Effort, current provider.Effort) (n int, first provider.Effort) {
	var last *provider.Effort
	var lastChange provider.Effort
	for _, e := range efforts {
		if e == nil {
			continue
		}
		if last == nil {
			first = *e
		} else if wireOf(*last) != wireOf(*e) {
			n++
			lastChange = *e
		}
		last = e
	}
	if n == 0 || wireOf(lastChange) != wireOf(current) {
		return 0, current
	}
	return n, first
}

func effortRequest(model string, efforts []*provider.Effort, current provider.Effort, strip bool) provider.Request {
	req := provider.Request{Model: model, Reasoning: current}
	for i, e := range efforts {
		if i > 0 {
			req.Messages = append(req.Messages, provider.Message{Role: provider.RoleAssistant, Text: "answer"})
		}
		m := provider.Message{Role: provider.RoleUser, Text: "question"}
		if e != nil && !strip {
			m.Effort, m.EffortSet = *e, true
		}
		req.Messages = append(req.Messages, m)
	}
	return req
}

func canon(t *rapid.T, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestProperty9EffortUpdateBody checks the openai body builder against the
// oracle. Semantics follow OpenCode (relative to the history of set user
// messages), not only the previous turn as design.md words it.
//
// Feature: opencode-parity-gaps, Property 9
// **Validates: Requirements 8.1-8.5**
func TestProperty9EffortUpdateBody(t *testing.T) {
	p := New(Config{})
	models := []struct {
		id        string
		supported bool
	}{{"gpt-6", true}, {"gpt-5", false}}
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 8).Draw(t, "n")
		efforts := make([]*provider.Effort, n)
		for i := range efforts {
			if rapid.IntRange(0, 5).Draw(t, "unset") != 0 {
				e := rapid.SampledFrom(propEfforts).Draw(t, "effort")
				efforts[i] = &e
			}
		}
		current := rapid.SampledFrom(propEfforts).Draw(t, "current")
		model := rapid.SampledFrom(models).Draw(t, "model")
		req := effortRequest(model.id, efforts, current, false)
		body := p.buildBody(req)
		if canon(t, body) != canon(t, p.buildBody(req)) {
			t.Fatal("body not deterministic")
		}
		count := markerCount(body)
		plain := p.buildBody(effortRequest(model.id, efforts, current, true))
		if !model.supported {
			if count != 0 || canon(t, body) != canon(t, plain) {
				t.Fatalf("unsupported %s: markers %d, body differs from top-level-only body", model.id, count)
			}
			return
		}
		want, first := oracleCount(efforts, current)
		if count != want {
			t.Fatalf("%s efforts %v current %s: %d markers, want %d", model.id, efforts, current, count, want)
		}
		if want == 0 {
			if canon(t, body) != canon(t, plain) {
				t.Fatal("no markers but body differs from top-level-only body")
			}
			return
		}
		frozen := p.buildBody(effortRequest(model.id, efforts, first, true))
		if topEffort(body) != topEffort(frozen) {
			t.Fatalf("top-level effort %q, want first-turn %q", topEffort(body), topEffort(frozen))
		}
		if last := lastMarkerEffort(body); last != topEffort(p.buildBody(effortRequest(model.id, efforts, current, true))) {
			t.Fatalf("last marker %q does not match requested effort", last)
		}
		if reflect.DeepEqual(body, plain) {
			t.Fatal("markers present but body equals plain body")
		}
	})
}

func markerCount(body map[string]any) int {
	n := 0
	for _, it := range body["input"].([]map[string]any) {
		if it["type"] == "configuration_update" {
			n++
		}
	}
	return n
}

func lastMarkerEffort(body map[string]any) string {
	out := ""
	for _, it := range body["input"].([]map[string]any) {
		if it["type"] == "configuration_update" {
			r, _ := it["reasoning"].(map[string]any)
			out, _ = r["effort"].(string)
		}
	}
	return out
}

func topEffort(body map[string]any) string {
	r, _ := body["reasoning"].(map[string]any)
	s, _ := r["effort"].(string)
	return s
}
