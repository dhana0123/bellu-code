package intellogin

import (
	"context"
	"encoding/json"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

// Feature: intel-graph-gateway, Property 11: Legacy connection migration
// **Validates: Requirements 7.1, 7.2**
func TestP11LegacyConnectionMigration(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		withAccess := rapid.Bool().Draw(rt, "withAccess")
		revokeFails := rapid.Bool().Draw(rt, "revokeFails")
		email := rapid.StringMatching(`[a-z]{1,8}@[a-z]{1,8}\.[a-z]{2,3}`).Draw(rt, "email")
		name := rapid.String().Draw(rt, "name")
		refresh := rapid.StringMatching(`rt_[A-Za-z0-9]{8,32}`).Draw(rt, "refresh")
		access := rapid.StringMatching(`bat_[A-Za-z0-9]{8,32}`).Draw(rt, "access")

		fake := intellogintest.New()
		defer fake.Close()
		if revokeFails {
			fake.FailRevoke(500)
		}
		vault := newFakeVault()
		clk := newClock()
		cleared, changed := 0, 0
		svc, err := NewService(Options{
			IntelURL:       fake.URL,
			Vault:          vault,
			Now:            clk.now,
			DeviceName:     "Bellu Code on test",
			ClearLegacyKey: func(context.Context) error { cleared++; return nil },
			OnChange:       func(context.Context) { changed++ },
		})
		if err != nil {
			rt.Fatal(err)
		}
		ctx := context.Background()

		conn := Connection{Email: email, Name: name, IntelURL: fake.URL, VerifiedAt: clk.now(), KeyLast4: last4(access)}
		b, _ := json.Marshal(conn)
		vault.m[EntryRefreshToken] = refresh
		vault.m[EntryAccount] = string(b)
		if withAccess {
			vault.m[EntryAccessToken] = access
		}

		st, err := svc.Status(ctx)
		if err != nil {
			rt.Fatal(err)
		}

		if withAccess {
			if st.State != StateConnected || !st.Connected || st.Email != email || st.Name != name ||
				st.IntelURL != fake.URL || st.KeyLast4 != last4(access) {
				rt.Fatalf("connected status changed: %+v", st)
			}
			if len(vault.m) != 3 || svc.AccessToken(ctx) != access {
				rt.Fatalf("entries touched: %v", vault.m)
			}
			if len(fake.Revoked()) != 0 || cleared != 0 || changed != 0 {
				rt.Fatalf("migration side effects: revoked=%v cleared=%d changed=%d", fake.Revoked(), cleared, changed)
			}
			return
		}

		if st.State != StateRevoked || st.Connected {
			rt.Fatalf("want revoked, got %+v", st)
		}
		if len(vault.m) != 0 {
			rt.Fatalf("vault entries left: %v", vault.m)
		}
		if svc.AccessToken(ctx) != "" {
			rt.Fatal("access token available after migration; hosted source would resolve")
		}
		if got := fake.Revoked(); !revokeFails && (len(got) != 1 || got[0] != refresh) {
			rt.Fatalf("revoked tokens %v, want [%s]", got, refresh)
		}
		if n := fake.Count("/oauth/revoke"); n != 1 {
			rt.Fatalf("revoke attempts %d, want 1", n)
		}
		if cleared != 1 {
			rt.Fatalf("ClearLegacyKey calls %d, want 1", cleared)
		}
		if changed == 0 {
			rt.Fatal("OnChange not called")
		}
		// A second read stays revoked and does not repeat the migration.
		if st2, _ := svc.Status(ctx); st2.State != StateRevoked || fake.Count("/oauth/revoke") != 1 || cleared != 1 {
			rt.Fatalf("second status %+v revokes=%d cleared=%d", st2, fake.Count("/oauth/revoke"), cleared)
		}
	})
}
