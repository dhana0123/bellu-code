package main

import (
	"context"
	"path/filepath"
	"testing"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

type fakeIntel struct{ connected bool }

func (f fakeIntel) Status(context.Context) (intellogin.Status, error) {
	return intellogin.Status{Connected: f.connected}, nil
}

func TestVulnResolverKinds(t *testing.T) {
	dir := t.TempDir()
	db, err := session.Open(context.Background(), filepath.Join(dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	creds := credential.Open(dir)
	cfg := coreconfig.Config{}
	mk := func(connected bool) func(context.Context) vulnsource.Plan {
		return planFunc(newVulnResolver(vulnResolverDeps{
			Intel: fakeIntel{connected}, Creds: creds, DB: db, Current: func() coreconfig.Config { return cfg },
			HostedURL: func() string { return "https://hosted.example" }, HostedKey: func() string { return "hk" },
		}))
	}
	ctx := context.Background()

	if pl := mk(false)(ctx); pl.Kind != vulnsource.KindBasic || pl.Checker == nil || pl.Engine != nil {
		t.Fatalf("basic: %+v", pl)
	}
	pl := mk(true)(ctx)
	if pl.Kind != vulnsource.KindHosted || pl.Engine == nil || pl.Engine.BSKGURL != "https://hosted.example" ||
		pl.Engine.Key() != "hk" || !pl.Engine.NoOSVFallback {
		t.Fatalf("hosted: %+v", pl)
	}

	cfg.Vuln = &coreconfig.Vuln{GraphURL: "https://own.example"}
	if pl := mk(false)(ctx); pl.Kind != vulnsource.KindBasic {
		t.Fatalf("url without key must stay basic: %+v", pl)
	}
	if err := creds.Set(vulnsource.OwnGraphKeyEntry, credential.Credential{Type: credential.TypeKey, Key: credential.Secret("ok")}); err != nil {
		t.Fatal(err)
	}
	pl = mk(false)(ctx)
	if pl.Kind != vulnsource.KindSelfHosted || pl.Engine.BSKGURL != "https://own.example" || pl.Engine.Key() != "ok" || pl.Engine.CacheKey != "self_hosted" {
		t.Fatalf("self_hosted: %+v", pl)
	}
	if pl := mk(true)(ctx); pl.Kind != vulnsource.KindHosted {
		t.Fatalf("intel wins: %+v", pl)
	}
}
