package provider

import (
	"net/http"
	"strings"
	"testing"
)

func TestDefaultHeadersPerProvider(t *testing.T) {
	old := Version
	Version = "1.2.3"
	defer func() { Version = old }()
	or := DefaultHeaders("openrouter")
	if or.Get("User-Agent") != "bellu/1.2.3" || or.Get("HTTP-Referer") == "" || or.Get("X-Title") != "Bellu Code" {
		t.Fatalf("openrouter headers %v", or)
	}
	if DefaultHeaders("azure").Get("User-Agent") != "bellu/1.2.3" {
		t.Fatal("azure should send a User-Agent")
	}
	for _, id := range []string{"anthropic", "openai", "google", "copilot"} {
		if len(DefaultHeaders(id)) != 0 {
			t.Errorf("%s should have no default headers", id)
		}
	}
}

func TestMergeHeadersConfigWins(t *testing.T) {
	got := MergeHeaders("openrouter", map[string]string{"x-title": "Mine", "X-Extra": "1"})
	if got["x-title"] != "Mine" || got["X-Title"] != "" || got["X-Extra"] != "1" || got["User-Agent"] == "" {
		t.Fatalf("merged %v", got)
	}
}

func TestDefaultHeadersCarryNoCredentials(t *testing.T) {
	for _, id := range []string{"openrouter", "azure"} {
		for k, vs := range DefaultHeaders(id) {
			l := strings.ToLower(k)
			if l == "authorization" || l == "api-key" || l == "x-api-key" {
				t.Errorf("%s default header %s is a credential", id, k)
			}
			_ = vs
		}
	}
	_ = http.Header{}
}
