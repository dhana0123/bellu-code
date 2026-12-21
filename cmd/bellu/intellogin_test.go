package main

import (
	"context"
	"net"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/cvesource"
	"github.com/dhana0123/bellu-code/internal/intellogin"
)

func TestIntelVaultRoundTrip(t *testing.T) {
	v := intelVault{credential.Open(t.TempDir())}
	ctx := context.Background()
	if _, ok, err := v.Get(ctx, intellogin.EntryRefreshToken); ok || err != nil {
		t.Fatalf("missing entry: ok=%v err=%v", ok, err)
	}
	if err := v.Put(ctx, intellogin.EntryRefreshToken, "rt-1"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put(ctx, intellogin.EntryAccount, `{"email":"a@b"}`); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := v.Get(ctx, intellogin.EntryRefreshToken); !ok || got != "rt-1" {
		t.Fatalf("got %q %v", got, ok)
	}
	if err := v.Delete(ctx, intellogin.EntryRefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := v.Get(ctx, intellogin.EntryRefreshToken); ok {
		t.Fatal("entry not deleted")
	}
	if got, ok, _ := v.Get(ctx, intellogin.EntryAccount); !ok || got == "" {
		t.Fatal("other entry lost")
	}
	if err := v.Delete(ctx, "intel/none"); err != nil {
		t.Fatalf("delete of a missing entry: %v", err)
	}
}

func TestIntelRedirectBase(t *testing.T) {
	for _, c := range []struct {
		ip   string
		want string
	}{
		{"127.0.0.1", "http://127.0.0.1:4096"},
		{"::1", "http://[::1]:4096"},
		{"0.0.0.0", ""},
		{"::", ""},
		{"192.168.1.5", ""},
	} {
		if got := intelRedirectBase(&net.TCPAddr{IP: net.ParseIP(c.ip), Port: 4096}); got != c.want {
			t.Errorf("%s: got %q want %q", c.ip, got, c.want)
		}
	}
}

func TestIntelBridgeStartLoopbackVsNot(t *testing.T) {
	b, err := newIntelBridge(credential.Open(t.TempDir()), "")
	if err != nil {
		t.Fatal(err)
	}
	b.bind(nil, nil, nil, "")
	if _, err := b.Start(""); err != intellogin.ErrCallbackUnreachable {
		t.Fatalf("no base: %v", err)
	}
	b.bind(nil, nil, nil, "http://127.0.0.1:4096")
	if u, err := b.Start(""); err != nil || u == "" {
		t.Fatalf("loopback: %q %v", u, err)
	}
	if _, err := newIntelBridge(credential.Open(t.TempDir()), "http://example.com"); err == nil {
		t.Fatal("non-loopback http intel.url accepted")
	}
}

type fakeModes struct {
	mode   cvesource.Mode
	actors []string
}

func (f *fakeModes) Mode() cvesource.Mode { return f.mode }
func (f *fakeModes) SetModeAudited(_ context.Context, v, actor string) (cvesource.Mode, error) {
	f.mode = cvesource.Mode(v)
	f.actors = append(f.actors, actor)
	return f.mode, nil
}

func TestIntelSwitchModeOnlyFromDB(t *testing.T) {
	b, err := newIntelBridge(credential.Open(t.TempDir()), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from    cvesource.Mode
		changed bool
	}{{cvesource.ModeDB, true}, {cvesource.ModeBoth, false}, {cvesource.ModeGraph, false}} {
		f := &fakeModes{mode: c.from}
		b.bind(nil, nil, f, "")
		if err := b.switchMode(context.Background()); err != nil {
			t.Fatal(err)
		}
		if c.changed != (len(f.actors) == 1) || (c.changed && (f.mode != cvesource.ModeBoth || f.actors[0] != "intel-login")) {
			t.Errorf("from %s: mode=%s actors=%v", c.from, f.mode, f.actors)
		}
		if !c.changed && f.mode != c.from {
			t.Errorf("from %s: mode changed to %s", c.from, f.mode)
		}
	}
}
