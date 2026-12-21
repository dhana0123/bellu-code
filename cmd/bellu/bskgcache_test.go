package main

import (
	"fmt"
	"strings"
	"testing"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
)

func TestBSKGResolveKeyPrecedenceAndRedaction(t *testing.T) {
	cfg := coreconfig.Default()
	w := &bskgWiring{cfg: func() coreconfig.Config { return cfg },
		hosted: func() (string, string) { return "https://intel.example/graph", "manager-key-123456" }}
	if got := w.resolve(); string(got.Key) != "manager-key-123456" || got.URL != "https://intel.example/graph" {
		t.Fatalf("hosted target not used: %+v", got)
	}
	// The retired hosted address in bskg.url is never used.
	cfg.BSKG.URL = "https://graph.belluai.com"
	w.hosted = nil
	if got := w.resolve(); got.URL != "" || got.Key != "" {
		t.Fatalf("legacy url kept: %+v", got)
	}
	w.hosted = func() (string, string) { return "https://intel.example/graph", "manager-key-123456" }
	cfg.BSKG.URL = ""
	cfg.BSKG.APIKey = "config-key-123456"
	got := w.resolve()
	if string(got.Key) != "config-key-123456" {
		t.Fatalf("config key should win")
	}
	for _, s := range []string{fmt.Sprint(got), fmt.Sprintf("%+v", got), fmt.Sprintf("%#v", got)} {
		if strings.Contains(s, "config-key") {
			t.Fatalf("key printed: %s", s)
		}
	}
	cfg.BSKG.APIKey = ""
	w.hosted = nil
	if w.resolve().Key != "" {
		t.Fatal("no key expected")
	}
}
