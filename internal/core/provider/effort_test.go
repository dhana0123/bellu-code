package provider_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestParseEffort(t *testing.T) {
	for _, s := range []string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		e, ok := provider.ParseEffort(s)
		if !ok || string(e) != s {
			t.Errorf("ParseEffort(%q) = %q, %v", s, e, ok)
		}
	}
	for _, s := range []string{"", "Low", " high", "ultra", "XHIGH"} {
		if e, ok := provider.ParseEffort(s); ok || e != provider.EffortNone {
			t.Errorf("ParseEffort(%q) = %q, %v, want rejected", s, e, ok)
		}
	}
}

func TestErrorReasoningSentNotSerialized(t *testing.T) {
	e := provider.NewError("anthropic", "m", 400, provider.KindInvalidRequest, "bad")
	e.ReasoningSent = true
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "reasoning") {
		t.Fatalf("ReasoningSent leaked into JSON: %s", b)
	}
}
