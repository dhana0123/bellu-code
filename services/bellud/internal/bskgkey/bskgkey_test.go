package bskgkey

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/bskg"
	"github.com/bellu/bellucode/services/bellud/internal/config"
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

func TestRegisterStoresInVaultAndAppliesClient(t *testing.T) {
	calls := 0
	srv := server(t, "bskg_abcdefgh1234", &calls)
	var applied *bskg.Client
	m := New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, func(c *bskg.Client) { applied = c })
	v := &memVault{}
	if err := m.AttachVault(context.Background(), v); err != nil {
		t.Fatal(err)
	}
	if err := m.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := m.State()
	if !st.Configured || st.Last4 != "1234" || !st.Persistent || v.val != "bskg_abcdefgh1234" || applied == nil {
		t.Fatalf("state %+v vault %q applied %v", st, v.val, applied != nil)
	}
}

func TestAttachVaultPrefersStoredKeyAndStoresEarlyKey(t *testing.T) {
	calls := 0
	srv := server(t, "bskg_early_key_9999", &calls)
	// Stored key wins and no registration happens.
	m := New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, nil)
	_ = m.AttachVault(context.Background(), &memVault{val: "bskg_stored_0000", set: true})
	if st := m.State(); st.Last4 != "0000" || !st.Persistent || calls != 0 {
		t.Fatalf("stored key: %+v calls %d", st, calls)
	}
	// A key registered before the vault opened is stored once it opens.
	m = New(config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}, nil)
	if err := m.Register(context.Background()); err != nil {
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

func TestEnsureOnlyRegistersWhenNeeded(t *testing.T) {
	calls := 0
	srv := server(t, "bskg_abcdefgh1234", &calls)
	cfg := config.CVE{BSKGURL: srv.URL, BSKGTimeout: time.Second}
	ctx := context.Background()
	_ = New(cfg, nil).Ensure(ctx, config.CVEModeDB)
	_ = New(config.CVE{BSKGTimeout: time.Second}, nil).Ensure(ctx, config.CVEModeBoth)
	withKey := cfg
	withKey.BSKGKey = "bskg_have_key_0000"
	_ = New(withKey, nil).Ensure(ctx, config.CVEModeBoth)
	if calls != 0 {
		t.Fatalf("unexpected registrations: %d", calls)
	}
	if err := New(cfg, nil).Ensure(ctx, config.CVEModeBoth); err != nil || calls != 1 {
		t.Fatalf("ensure: %v calls %d", err, calls)
	}
}

func TestRegisterFailureKeepsCurrentKeyAndNoURLIsNotConfigured(t *testing.T) {
	m := New(config.CVE{BSKGTimeout: time.Second}, nil)
	if err := m.Register(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer down.Close()
	m = New(config.CVE{BSKGURL: down.URL, BSKGKey: "bskg_old_key_0001", BSKGTimeout: time.Second}, nil)
	if err := m.Register(context.Background()); bskg.Cause(err) != bskg.CauseRateLimited {
		t.Fatalf("cause %q", bskg.Cause(err))
	}
	if m.State().Last4 != "0001" {
		t.Fatal("a failed registration must keep the current key")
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
