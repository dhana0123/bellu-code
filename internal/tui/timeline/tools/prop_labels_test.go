package tools

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

type lbEntry struct {
	Tool    string          `json:"tool"`
	Status  string          `json:"status"`
	Variant string          `json:"variant"`
	Input   json.RawMessage `json:"input"`
	Icon    string          `json:"icon"`
	Text    string          `json:"text"`
	Pending bool            `json:"pending"`
	Path    string          `json:"path"`
}

type lbFixture struct {
	Tools        []string  `json:"tools"`
	Unregistered string    `json:"unregistered"`
	Labels       []lbEntry `json:"labels"`
}

func lbLoad(t testing.TB) lbFixture {
	t.Helper()
	b, err := os.ReadFile("../../fixtures/tool-labels.json")
	if err != nil {
		t.Fatal(err)
	}
	var f lbFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Labels) == 0 {
		t.Fatal("empty fixture")
	}
	return f
}

// lbCheck compares one fixture entry with the Go label.
type lbT interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

func lbCheck(t lbT, e lbEntry) {
	// The raw input keeps the fixture's key order, which the summary follows.
	data, err := json.Marshal(map[string]any{"tool": e.Tool, "status": e.Status, "input": e.Input})
	if err != nil {
		t.Fatal(err)
	}
	p := wire.Part{ID: "p1", Type: wire.PartTool, Data: data}
	v, ok := ViewOf(p)
	if !ok {
		t.Fatalf("%s/%s/%s: not a tool part", e.Tool, e.Status, e.Variant)
	}
	l := LabelFor(v)
	want := e.Text
	got := l.Text
	if IsPending(v) != e.Pending {
		t.Errorf("%s/%s/%s: pending %v, want %v", e.Tool, e.Status, e.Variant, IsPending(v), e.Pending)
	}
	if e.Pending {
		got = l.Running
	}
	if l.Icon != e.Icon || got != want {
		t.Errorf("%s/%s/%s: got %q %q, want %q %q", e.Tool, e.Status, e.Variant, l.Icon, got, e.Icon, want)
	}
	if e.Path != "" && pathOf(v.Input) != e.Path {
		t.Errorf("%s/%s/%s: path %q, want %q", e.Tool, e.Status, e.Variant, pathOf(v.Input), e.Path)
	}
	if n := len([]rune(InputSummary(v))); n > MaxSummary {
		t.Errorf("%s/%s/%s: summary %d > %d", e.Tool, e.Status, e.Variant, n, MaxSummary)
	}
}

// Feature: bellu-code-tui, Property 23: Tool labels and generic summaries match the Web_App
// Validates: Requirements 7.2, 7.14
func TestLbFixtureLoop(t *testing.T) {
	f := lbLoad(t)
	for _, e := range f.Labels {
		lbCheck(t, e)
	}
}

// Feature: bellu-code-tui, Property 23: Tool labels and generic summaries match the Web_App
// Validates: Requirements 7.2, 7.14
func TestLbFixtureProperty(t *testing.T) {
	f := lbLoad(t)
	termtest.Check(t, func(rt *rapid.T) {
		lbCheck(rt, rapid.SampledFrom(f.Labels).Draw(rt, "entry"))
	})
}

// Feature: bellu-code-tui, Property 23: Tool labels and generic summaries match the Web_App
// Validates: Requirements 7.2, 7.14
func TestLbRegistryKeysMatchFixture(t *testing.T) {
	b, err := os.ReadFile("../../fixtures/tool-registry.json")
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range Registry {
		got = append(got, k)
	}
	sort.Strings(got)
	sort.Strings(r.Keys)
	if strings.Join(got, ",") != strings.Join(r.Keys, ",") {
		t.Fatalf("registry %v, fixture %v", got, r.Keys)
	}
	f := lbLoad(t)
	ft := append([]string(nil), f.Tools...)
	sort.Strings(ft)
	if strings.Join(ft, ",") != strings.Join(r.Keys, ",") {
		t.Fatalf("labels fixture tools %v, registry fixture %v", ft, r.Keys)
	}
}

// Feature: bellu-code-tui, Property 23: Tool labels and generic summaries match the Web_App
// Validates: Requirements 7.2, 7.14
func TestLbGenericSummaryBounded(t *testing.T) {
	f := lbLoad(t)
	termtest.Check(t, func(rt *rapid.T) {
		in := map[string]any{}
		for i, n := 0, rapid.IntRange(0, 8).Draw(rt, "n"); i < n; i++ {
			k := rapid.StringMatching(`[a-z]{1,8}`).Draw(rt, "key")
			in[k] = rapid.String().Draw(rt, "val")
		}
		if rapid.Bool().Draw(rt, "long") {
			in["big"] = strings.Repeat("y", rapid.IntRange(150, 2000).Draw(rt, "len"))
		}
		v, ok := ViewOf(toolPart("p", f.Unregistered, "completed", in, nil))
		if !ok {
			rt.Fatal("not a tool part")
		}
		if n := len([]rune(InputSummary(v))); n > 200 {
			rt.Fatalf("summary %d runes", n)
		}
	})
	for _, n := range []int{0, 199, 200, 201, 5000} {
		v := view(t, f.Unregistered, "completed", map[string]any{"a": strings.Repeat("x", n)}, nil)
		if len([]rune(InputSummary(v))) > 200 {
			t.Fatalf("len %d too long", n)
		}
	}
}
