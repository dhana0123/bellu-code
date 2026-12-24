package route

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestSelect(t *testing.T) {
	info := func(pkg string) *provider.ModelInfo { return &provider.ModelInfo{Package: pkg} }
	cases := []struct {
		provider, model string
		info            *provider.ModelInfo
		api             API
	}{
		{"azure", "my-dep", nil, APIResponses},
		{"azure", "my-dep", info(Prefix + "azure"), APIResponses},
		{"azure", "my-dep", info(Prefix + "azure/chat"), APIChat},
		{"xai", "grok-4", nil, APIResponses},
		{"xai", "grok-4", info(Prefix + "xai"), APIResponses},
		{"xai", "grok-3", info(Prefix + "openai-compatible"), APIChat},
		{"github-copilot", "gpt-5", nil, APIResponses},
		{"github-copilot", "gpt-5.1-codex", nil, APIResponses},
		{"github-copilot", "gpt-6", nil, APIResponses},
		{"github-copilot", "gpt-5-mini", nil, APIChat},
		{"github-copilot", "gpt-4.1", nil, APIChat},
		{"github-copilot", "gpt-5-chat-latest", nil, APIChat},
		{"github-copilot", "grok-code-fast-1", nil, APIResponses},
		{"github-copilot", "mai-code-1", nil, APIResponses},
		{"github-copilot", "gemini-2.5-pro", nil, APIChat},
		{"github-copilot", "claude-sonnet-4", nil, APIChat},
		{"github-copilot", "gemini-2.5-pro", info(Prefix + "openai"), APIResponses},
		{"openai", "gpt-5", nil, APIChat},
	}
	for _, c := range cases {
		api, pkg := Select(c.provider, c.model, c.info)
		if api != c.api {
			t.Errorf("%s/%s: api %s, want %s", c.provider, c.model, api, c.api)
		}
		if pkg == "" {
			t.Errorf("%s/%s: empty package", c.provider, c.model)
		}
	}
}

func TestRetarget(t *testing.T) {
	orig := &provider.ModelInfo{Package: "a"}
	got := Retarget(provider.Request{Info: orig}, "b")
	if got.Info.Package != "b" || orig.Package != "a" {
		t.Fatalf("got %q orig %q", got.Info.Package, orig.Package)
	}
	if Retarget(provider.Request{}, "b").Info != nil {
		t.Fatal("nil info changed")
	}
}
