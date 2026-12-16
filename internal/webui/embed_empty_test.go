//go:build !embedweb

package webui

import (
	"strings"
	"testing"
)

func TestEmbeddedDefaultEmpty(t *testing.T) {
	h, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if w := do(h, "GET", "/"); w.Code != 404 || !strings.Contains(w.Body.String(), "app_build_missing") {
		t.Fatal("want app_build_missing 404")
	}
}
