package main

import (
	"fmt"
	"strings"
	"testing"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
)

func TestBSKGResolveKeyPrecedenceAndRedaction(t *testing.T) {
	cfg := coreconfig.Default()
	w := &bskgWiring{cfg: func() coreconfig.Config { return cfg }, keyOf: func() string { return "manager-key-123456" }}
	if got := w.resolve(); string(got.Key) != "manager-key-123456" || got.URL != coreconfig.DefaultBSKGURL {
		t.Fatalf("manager key not used: %+v", got)
	}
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
	w.keyOf = nil
	if w.resolve().Key != "" {
		t.Fatal("no key expected")
	}
}
