package config

import (
	"strings"
	"testing"
)

func TestIntelURL(t *testing.T) {
	for _, ok := range []string{"https://intel.belluai.com", "http://localhost:8080", "http://127.0.0.1:1", "http://[::1]:2"} {
		if err := ValidateIntelURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://intel.belluai.com", "https://u:p@x.com", "https://x.com?q=1", "https://x.com#f", "ftp://x.com", "https://"} {
		if err := ValidateIntelURL(bad); err == nil || !strings.Contains(err.Error(), "intel.url") {
			t.Errorf("%s: err=%v", bad, err)
		}
	}
}

func TestIntelDefaultAndEnv(t *testing.T) {
	r, err := Load(Options{Getenv: func(k string) string { return "" }})
	if err != nil || r.Config.Intel == nil || r.Config.Intel.URL != DefaultIntelURL {
		t.Fatalf("default: %+v %v", r.Config.Intel, err)
	}
	r, err = Load(Options{Getenv: func(k string) string {
		if k == "BELLU_INTEL_URL" {
			return "http://127.0.0.1:9"
		}
		return ""
	}})
	if err != nil || r.Config.Intel.URL != "http://127.0.0.1:9" {
		t.Fatalf("env: %+v %v", r.Config.Intel, err)
	}
	_, err = Load(Options{Getenv: func(k string) string {
		if k == "BELLU_INTEL_URL" {
			return "http://example.com"
		}
		return ""
	}})
	if err == nil || !strings.Contains(err.Error(), "intel.url") {
		t.Fatalf("want intel.url error, got %v", err)
	}
}
