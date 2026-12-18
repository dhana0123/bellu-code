package provider

import (
	"reflect"
	"strings"
	"testing"
)

func TestCacheMarksDefault(t *testing.T) {
	m := CachePlan{}.Marks(3, 3, 5)
	want := CacheMarks{Tool: true, System: []int{0, 2}, Messages: []int{4}}
	if !reflect.DeepEqual(m, want) || m.Count() != MaxCacheMarks {
		t.Fatalf("marks = %+v", m)
	}
	// One system block is both first and last and gets a single mark.
	if m := (CachePlan{}).Marks(1, 1, 1); m.Count() != 3 || !reflect.DeepEqual(m.System, []int{0}) {
		t.Fatalf("one block: %+v", m)
	}
	if m := (CachePlan{}).Marks(0, 0, 0); m.Count() != 0 {
		t.Fatalf("empty request: %+v", m)
	}
	if m := (CachePlan{Off: true, Key: "k"}).Marks(3, 3, 5); m.Count() != 0 {
		t.Fatalf("off: %+v", m)
	}
}

func TestCacheMarksBudget(t *testing.T) {
	// The tail would take five marks; tools and system come first and the
	// tail gets what is left, starting with its oldest message.
	m := CachePlan{Tools: true, System: true, TailMsgs: 5}.Marks(2, 2, 10)
	if m.Count() != MaxCacheMarks || !reflect.DeepEqual(m.Messages, []int{5}) {
		t.Fatalf("marks = %+v", m)
	}
	if m := (CachePlan{TailMsgs: 2}).Marks(2, 2, 3); m.Tool || m.System != nil || !reflect.DeepEqual(m.Messages, []int{1, 2}) {
		t.Fatalf("tail only: %+v", m)
	}
}

func TestGatewayMarks(t *testing.T) {
	full := CacheMarks{Tool: true, System: []int{0, 1}, Messages: []int{2}}
	for model, want := range map[string]CacheMarks{
		"anthropic/claude-sonnet-4":     full,
		"~anthropic/claude-sonnet-last": full,
		"qwen/qwen3-coder":              {System: []int{0, 1}, Messages: []int{2}},
		"openai/gpt-5":                  {},
		"google/gemini-2.5-pro":         {},
	} {
		if got := (CachePlan{}).GatewayMarks(model, 1, 2, 3); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", model, got, want)
		}
	}
	if got := (CachePlan{Off: true}).GatewayMarks("qwen/qwen3", 1, 2, 3); got.Count() != 0 {
		t.Errorf("off: %+v", got)
	}
}

func TestCacheKey(t *testing.T) {
	if k := (CachePlan{Key: "ses_1"}).CacheKey(); k != "ses_1" {
		t.Fatalf("key = %q", k)
	}
	if k := (CachePlan{Key: "ses_1", Off: true}).CacheKey(); k != "" {
		t.Fatalf("off key = %q", k)
	}
	long := strings.Repeat("é", 70)
	if k := (CachePlan{Key: long}).CacheKey(); len([]rune(k)) != MaxCacheKeyLen {
		t.Fatalf("long key has %d characters", len([]rune(k)))
	}
}

func TestSplitCacheOption(t *testing.T) {
	opts := map[string]any{"cache": "none", "x": 1}
	plan, rest := SplitCacheOption(CachePlan{Key: "k"}, opts)
	if !plan.Off || plan.Key != "k" || !reflect.DeepEqual(rest, map[string]any{"x": 1}) || opts["cache"] != "none" {
		t.Fatalf("plan %+v rest %v opts %v", plan, rest, opts)
	}
	if plan, _ := SplitCacheOption(CachePlan{}, map[string]any{"cache": "1h"}); plan.Off || plan.TTL != "1h" {
		t.Fatalf("ttl plan %+v", plan)
	}
	if plan, rest := SplitCacheOption(CachePlan{}, nil); plan != (CachePlan{}) || rest != nil {
		t.Fatalf("no option: %+v %v", plan, rest)
	}
}
