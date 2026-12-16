package cve

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgkey"
	"github.com/dhana0123/bellu-code/internal/cvesource"
)

type fakeKeys struct {
	st  KeyState
	err error
}

func (f *fakeKeys) KeyState() KeyState { return f.st }
func (f *fakeKeys) Register(context.Context) error {
	if f.err != nil {
		return f.err
	}
	f.st = KeyState{URL: f.st.URL, Configured: true, Last4: "1234", Persistent: true}
	return nil
}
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

func TestRegisterAndRemoveKey(t *testing.T) {
	f := &fakeKeys{}
	h := withKeys(t, true, f)
	if w, m := do(h, "POST", "/bskg/key", ""); w.Code != 200 || m["configured"] != true || m["last4"] != "1234" || strings.Contains(w.Body.String(), "bskg_") {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	if w, m := do(h, "DELETE", "/bskg/key", ""); w.Code != 200 || m["configured"] != false {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
}

func TestRegisterKeyErrors(t *testing.T) {
	if w, m := do(withKeys(t, true, &fakeKeys{err: bskgkey.ErrNotConfigured}), "POST", "/bskg/key", ""); w.Code != 400 || m["field"] != "url" {
		t.Fatalf("no url: %d %s", w.Code, w.Body)
	}
	down := &fakeKeys{err: &bskg.GapError{Cause: bskg.CauseUnreachable}}
	if w, m := do(withKeys(t, true, down), "POST", "/bskg/key", ""); w.Code != 500 || m["code"] != "unreachable" {
		t.Fatalf("down: %d %s", w.Code, w.Body)
	}
	if w, m := do(withKeys(t, false, &fakeKeys{}), "POST", "/bskg/key", ""); w.Code != 400 || m["field"] != "mode" {
		t.Fatalf("flag off: %d %s", w.Code, w.Body)
	}
	if w, _ := do(withKeys(t, true, nil), "POST", "/bskg/key", ""); w.Code != 404 {
		t.Fatalf("no manager: %d", w.Code)
	}
}

type fakeCache struct{ st CacheStatus }

func (f fakeCache) CacheStatus() CacheStatus { return f.st }

func TestBSKGCacheStatus(t *testing.T) {
	at := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	e := setup(t, cvesource.ModeDB, true, false)
	h := New(Deps{Source: e.src, Cache: fakeCache{CacheStatus{Configured: true, LastSuccessAt: &at, Fresh: 3, Stale: 2, Failed: 1, LastError: "unreachable"}}}, Flags{Scanners: true})
	w, m := do(h, "GET", "/bskg/status", "")
	if w.Code != 200 || m["configured"] != true || m["last_success_at"] != "2025-01-02T03:04:05Z" ||
		m["fresh"] != float64(3) || m["stale"] != float64(2) || m["failed"] != float64(1) || m["last_error"] != "unreachable" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// Never synced: null time, empty error, still all six fields.
	h = New(Deps{Source: e.src, Cache: fakeCache{}}, Flags{Scanners: true})
	w, m = do(h, "GET", "/bskg/status", "")
	if v, ok := m["last_success_at"]; !ok || v != nil || m["last_error"] != "" || m["configured"] != false {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// No cache: 404, and the scanners flag does not matter.
	if w, _ := do(New(Deps{Source: e.src}, Flags{Scanners: true}), "GET", "/bskg/status", ""); w.Code != 404 {
		t.Fatalf("no cache: %d", w.Code)
	}
	if w, _ := do(New(Deps{Cache: fakeCache{}}, Flags{}), "GET", "/bskg/status", ""); w.Code != 200 {
		t.Fatalf("flags off: %d", w.Code)
	}
}
