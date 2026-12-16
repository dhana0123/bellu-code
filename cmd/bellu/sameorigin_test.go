package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestIntegrationSameOriginServing checks that the built app and the API are
// served from one host and port, and that deep links fall back to index.html.
func TestIntegrationSameOriginServing(t *testing.T) {
	dist := t.TempDir()
	const index = `<!doctype html><html><body>bellu-app-shell</body></html>`
	if err := os.MkdirAll(filepath.Join(dist, "_assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "_assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	inst := startBellud(t, "BELLU_WEB_DIST="+dist)
	inst.waitInfo(t, 90*time.Second)

	fetch := func(path string) (int, string, string) {
		resp, err := inst.get(path, true)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
	}

	// Root and deep links return index.html.
	for _, p := range []string{"/", "/index.html", "/session/abc123", "/settings/providers/deep"} {
		code, ct, body := fetch(p)
		if code != 200 || body != index || !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s: status %d content-type %q body %q", p, code, ct, body)
		}
	}
	// Built assets are served from the same origin.
	if code, _, body := fetch("/_assets/app.js"); code != 200 || body != "console.log(1)" {
		t.Fatalf("asset: %d %q", code, body)
	}
	// A missing hashed asset is a 404, not the app shell.
	if code, _, body := fetch("/_assets/missing.js"); code != 404 || strings.Contains(body, "bellu-app-shell") {
		t.Fatalf("missing asset: %d %q", code, body)
	}
	// The API stays on the same port and is not shadowed by the fallback.
	code, _, body := fetch("/api/info")
	if code != 200 || strings.Contains(body, "bellu-app-shell") {
		t.Fatalf("api/info: %d %q", code, body)
	}
}
