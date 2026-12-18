package modelpick

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
)

func TestSmallModel(t *testing.T) {
	models := []catalog.Model{
		model("openai", "gpt-5", "2025-08-07"),
		model("openai", "gpt-5-nano", "2025-08-07"),
		model("openai", "gpt-5-mini", "2025-08-08"),
		model("google", "gemini-2.5-pro", "2025-06-01"),
		model("google", "gemini-2.5-flash", "2025-06-01"),
		model("google", "gemini-2.5-flash-lite", "2025-06-01"),
		model("anthropic", "claude-sonnet-4-5", "2025-09-29"),
		model("anthropic", "claude-haiku-4-5", "2025-10-15"),
		model("mistral", "mistral-large", "2025-01-01"),
	}
	keys := creds{"openai": true, "google": true, "anthropic": true, "mistral": true}
	ids := []string{"openai", "google", "anthropic", "mistral"}
	r := fixture{creds: keys, keyed: ids, models: models}.resolver(t)
	for primary, want := range map[string]string{
		"openai/gpt-5":                "openai/gpt-5-mini", // newest of the family
		"google/gemini-2.5-pro":       "google/gemini-2.5-flash-lite",
		"anthropic/claude-sonnet-4-5": "anthropic/claude-haiku-4-5",
		"mistral/mistral-large":       "", // no small family: the session model
		"bad":                         "",
	} {
		if got := r.SmallModel(primary); got != want {
			t.Errorf("SmallModel(%q) = %q, want %q", primary, got, want)
		}
	}

	// small_model wins when available; an unusable one is skipped.
	r = fixture{cfg: config.Config{SmallModel: "google/gemini-2.5-flash"}, creds: keys, keyed: ids, models: models}.resolver(t)
	if got := r.SmallModel("openai/gpt-5"); got != "google/gemini-2.5-flash" {
		t.Errorf("small_model: got %q", got)
	}
	r = fixture{cfg: config.Config{SmallModel: "nokey/x"}, creds: keys, keyed: ids, models: models}.resolver(t)
	if got := r.SmallModel("anthropic/claude-sonnet-4-5"); got != "anthropic/claude-haiku-4-5" {
		t.Errorf("unusable small_model: got %q", got)
	}

	// A disabled small model is not picked.
	off := append([]catalog.Model{}, models...)
	off[7].Disabled = true
	r = fixture{creds: keys, keyed: ids, models: off}.resolver(t)
	if got := r.SmallModel("anthropic/claude-sonnet-4-5"); got != "" {
		t.Errorf("disabled: got %q", got)
	}
}
