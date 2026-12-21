package intellogin

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

// Feature: bellu-intel-login, Property 14: Disconnect always clears
// **Validates: Requirements 13.1, 13.2**
func TestP14DisconnectAlwaysClears(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		prior := rapid.SampledFrom([]string{"connected", "revoked", "device", "nothing", "connected+device"}).Draw(rt, "prior")
		outcome := rapid.SampledFrom([]string{"success", "5xx", "timeout", "unreachable", "cancelled"}).Draw(rt, "outcome")

		fake := intellogintest.New()
		defer fake.Close()
		vault := newFakeVault()
		clk := newClock()
		clears := 0
		svc, err := NewService(Options{
			IntelURL:   fake.URL,
			HTTPClient: &http.Client{Timeout: 60 * time.Millisecond},
			Vault:      vault,
			OnChange:   func(context.Context) { clears++ },
			Now:        clk.now,
			DeviceName: "Bellu Code on test",
		})
		if err != nil {
			rt.Fatal(err)
		}
		ctx := context.Background()

		if strings.Contains(prior, "connected") || prior == "revoked" {
			u, err := svc.Start("http://127.0.0.1:4096")
			if err != nil {
				rt.Fatal(err)
			}
			state, code := p14Authorize(rt, u)
			if err := svc.Callback(ctx, state, code); err != nil {
				rt.Fatal(err)
			}
		}
		if prior == "revoked" {
			fake.InvalidateRefresh(true)
			clk.add(2 * VerifyInterval)
			if s, _ := svc.Status(ctx); s.State != StateRevoked {
				rt.Fatalf("setup: want revoked, got %+v", s)
			}
		}
		if strings.Contains(prior, "device") {
			if _, err := svc.DeviceStart(ctx); err != nil {
				rt.Fatal(err)
			}
		}

		dctx := ctx
		switch outcome {
		case "5xx":
			fake.FailRevoke(500)
		case "timeout":
			fake.SetDelay(400 * time.Millisecond)
		case "unreachable":
			fake.Close()
		case "cancelled":
			c, cancel := context.WithCancel(ctx)
			cancel()
			dctx = c
		}

		before := clears
		up, err := svc.Disconnect(dctx)
		if err != nil {
			rt.Fatalf("Disconnect error: %v", err)
		}
		if outcome == "success" && prior != "nothing" && prior != "device" && prior != "revoked" && !up {
			rt.Fatalf("success outcome should confirm revocation")
		}
		if outcome != "success" && up {
			rt.Fatalf("upstreamRevoked true on outcome %s", outcome)
		}
		for e := range vault.m {
			if strings.HasPrefix(e, "intel/") {
				rt.Fatalf("vault entry %q left", e)
			}
		}
		if clears <= before {
			rt.Fatal("OnChange not called")
		}
		if _, ok := svc.flows.Device(); ok {
			rt.Fatal("device flow pending")
		}
		if s, err := svc.Status(ctx); err != nil || s.State != StateDisconnected || s.Connected {
			rt.Fatalf("status %+v %v", s, err)
		}
	})
}

func p14Authorize(t *rapid.T, u string) (state, code string) {
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := resp.Location()
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	return q.Get("state"), q.Get("code")
}
