package reasoning

import (
	"maps"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

// Feature: reasoning-timeline-parity, Property 5: Reasoning touches only reasoning keys
//
// **Validates: Requirements 3.1, 3.10**
func TestPropertyMergeOverwritesOnlyOptionKeys(t *testing.T) {
	keys := rapid.SampledFrom([]string{"a", "b", "thinking", "reasoning", "reasoning_effort", "thinkingConfig", "model"})
	vals := rapid.MapOf(keys, rapid.IntRange(0, 9))
	rapid.Check(t, func(t *rapid.T) {
		before := vals.Draw(t, "body")
		opts := vals.Draw(t, "opts")
		body := map[string]any{}
		for k, v := range before {
			body[k] = v
		}
		o := map[string]any{}
		for k, v := range opts {
			o[k] = v
		}
		want := maps.Clone(body)
		for k, v := range o {
			want[k] = v
		}
		if got := Merge(body, o); got != (len(o) > 0) {
			t.Fatalf("Merge = %v, want %v", got, len(o) > 0)
		}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("body = %v, want %v", body, want)
		}
	})
}
