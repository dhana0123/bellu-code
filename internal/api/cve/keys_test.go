package cve

import (
	"context"
	"net/http"
	"testing"

	"github.com/dhana0123/bellu-code/internal/cvesource"
)

type fakeKeys struct {
	st KeyState
}

func (f *fakeKeys) KeyState() KeyState           { return f.st }
func (f *fakeKeys) Remove(context.Context) error { f.st.Configured, f.st.Last4 = false, ""; return nil }

func withKeys(t *testing.T, graphOn bool, k KeyManager) http.Handler {
	t.Helper()
	e := setup(t, cvesource.ModeDB, true, graphOn)
	return New(Deps{Source: e.src, Modes: e.src, Keys: k}, Flags{Scanners: true, Graph: graphOn})
}

func TestStatusShowsKeyStateWithoutKey(t *testing.T) {
	h := withKeys(t, true, &fakeKeys{st: KeyState{URL: "https://bskg.example", Configured: true, Last4: "9999"}})
	w, m := do(h, "GET", "/status", "")
	key, _ := m["bskgKey"].(map[string]any)
	if w.Code != 200 || m["bskgUrl"] != "https://bskg.example" || key["last4"] != "9999" || key["configured"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// No manager: empty key state, same shape.
	_, m = do(withKeys(t, true, nil), "GET", "/status", "")
	if key, _ := m["bskgKey"].(map[string]any); key["configured"] != false || m["bskgUrl"] != "" {
		t.Fatalf("no manager: %v", m)
	}
}

func TestRemoveKey(t *testing.T) {
	f := &fakeKeys{st: KeyState{Configured: true, Last4: "1234"}}
	h := withKeys(t, true, f)
	if w, m := do(h, "DELETE", "/bskg/key", ""); w.Code != 200 || m["configured"] != false {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if w, _ := do(withKeys(t, true, nil), "DELETE", "/bskg/key", ""); w.Code != 404 {
		t.Fatalf("no manager: %d", w.Code)
	}
	if w, m := do(withKeys(t, false, &fakeKeys{}), "DELETE", "/bskg/key", ""); w.Code != 400 || m["field"] != "mode" {
		t.Fatalf("flag off: %d %s", w.Code, w.Body)
	}
}
