package bskgkey

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/config"
)

type memVault struct {
	val string
	set bool
	err error
}

func (v *memVault) Get(context.Context) (string, bool) { return v.val, v.set }
func (v *memVault) Put(_ context.Context, k string) error {
	if v.err != nil {
		return v.err
	}
	v.val, v.set = k, true
	return nil
}
func (v *memVault) Delete(context.Context) error { v.val, v.set = "", false; return nil }

func server(t *testing.T, key string, calls *int) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"key":"` + key + `"}`))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestAttachVaultPrefersStoredKeyAndStoresEarlyKey(t *testing.T) {
	calls := 0
	srv := server(t, "bskg_early_key_9999", &calls)
	// Stored key wins.
	m := New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, nil)
	_ = m.AttachVault(context.Background(), &memVault{val: "bskg_stored_0000", set: true})
	if st := m.State(); st.Last4 != "0000" || !st.Persistent || calls != 0 {
		t.Fatalf("stored key: %+v calls %d", st, calls)
	}
	// A key set before the vault opened is stored once it opens.
	m = New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, nil)
	if err := m.Set(context.Background(), "bskg_early_key_9999"); err != nil {
		t.Fatal(err)
	}
	if m.State().Persistent {
		t.Fatal("no vault yet: key must be memory only")
	}
	v := &memVault{}
	if err := m.AttachVault(context.Background(), v); err != nil || v.val != "bskg_early_key_9999" || !m.State().Persistent {
		t.Fatalf("attach: %v vault %q", err, v.val)
	}
}

func TestRemoveClearsVaultButKeepsEnvironmentKey(t *testing.T) {
	v := &memVault{val: "bskg_stored_0000", set: true}
	m := New(config.CVE{}, nil)
	_ = m.AttachVault(context.Background(), v)
	if err := m.Remove(context.Background()); err != nil || v.set || m.State().Configured {
		t.Fatalf("remove: %v vault set %v state %+v", err, v.set, m.State())
	}
	env := New(config.CVE{BSKGKey: "bskg_env_key_7777"}, nil)
	_ = env.Remove(context.Background())
	if !env.State().Configured {
		t.Fatal("an environment key stays in use")
	}
}

func TestStateNeverContainsFullKey(t *testing.T) {
	m := New(config.CVE{BSKGKey: "short"}, nil)
	if st := m.State(); st.Last4 != "" || !st.Configured {
		t.Fatalf("short key must not reveal characters: %+v", st)
	}
}

func TestSetStoresKeyWithoutRegistering(t *testing.T) {
	calls := 0
	srv := server(t, "bskg_unused_0000", &calls)
	applied := 0
	m := New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, func(*bskg.Client) { applied++ })
	if err := m.Set(context.Background(), "  "); !errors.Is(err, ErrEmptyKey) {
		t.Fatalf("blank key: %v", err)
	}
	// Memory only before the vault opens, then stored on attach.
	if err := m.Set(context.Background(), "bskg_intel_key_5678"); err != nil {
		t.Fatal(err)
	}
	if st := m.State(); !st.Configured || st.Last4 != "5678" || st.Persistent || calls != 0 || applied != 1 {
		t.Fatalf("state %+v calls %d applied %d", st, calls, applied)
	}
	v := &memVault{}
	if err := m.AttachVault(context.Background(), v); err != nil || v.val != "bskg_intel_key_5678" {
		t.Fatalf("attach: %v vault %q", err, v.val)
	}
	// With the vault open, Set replaces the key and persists it.
	if err := m.Set(context.Background(), "bskg_other_key_4321"); err != nil {
		t.Fatal(err)
	}
	if st := m.State(); st.Last4 != "4321" || !st.Persistent || v.val != "bskg_other_key_4321" {
		t.Fatalf("state %+v vault %q", st, v.val)
	}
	// A vault failure keeps the current key.
	v.err = errors.New("boom")
	if err := m.Set(context.Background(), "bskg_third_key_0001"); err == nil || m.Key() != "bskg_other_key_4321" {
		t.Fatalf("err %v key kept %q", err, m.Key())
	}
}
