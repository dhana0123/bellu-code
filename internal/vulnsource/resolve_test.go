package vulnsource

import (
	"context"
	"testing"
)

func TestResolveTable(t *testing.T) {
	cases := []struct {
		in   Inputs
		want Kind
	}{
		{Inputs{IntelValid: true}, KindHosted},
		{Inputs{IntelValid: true, GraphURL: "https://g", GraphKey: true}, KindHosted},
		{Inputs{GraphURL: "https://g", GraphKey: true}, KindSelfHosted},
		{Inputs{GraphURL: "https://g"}, KindBasic},
		{Inputs{GraphKey: true}, KindBasic},
		{Inputs{}, KindBasic},
	}
	for _, c := range cases {
		if got := Resolve(c.in); got != c.want {
			t.Errorf("Resolve(%+v)=%s want %s", c.in, got, c.want)
		}
	}
}

func TestLabels(t *testing.T) {
	for k, l := range map[Kind]string{KindBasic: "Basic · OSV", KindHosted: "Full · Hosted", KindSelfHosted: "Full · Self-hosted"} {
		if k.Label() != l {
			t.Errorf("%s label %q", k, k.Label())
		}
	}
}

func TestResolverReadsFreshAndPlans(t *testing.T) {
	intel, url, key := false, "", ""
	r := &Resolver{
		IntelValid: func() bool { return intel },
		GraphURL:   func() string { return url },
		GraphKey:   func() string { return key },
		HostedURL:  func() string { return "https://hosted" },
		HostedKey:  func() string { return "hk" },
		Checker:    &Checker{},
	}
	ctx := context.Background()
	if a := r.Active(ctx); a.Kind != KindBasic || a.Label != "Basic · OSV" {
		t.Fatalf("got %+v", a)
	}
	if p, _ := r.Plan(ctx); p.Checker == nil || p.Engine != nil {
		t.Fatalf("basic plan %+v", p)
	}
	url, key = "https://own", "ok"
	if r.Active(ctx).Kind != KindSelfHosted {
		t.Fatal("expected self_hosted")
	}
	p, _ := r.Plan(ctx)
	if p.Engine == nil || p.Engine.BSKGURL != "https://own" || p.Engine.Key() != "ok" || !p.Engine.NoOSVFallback || p.Engine.CacheKey != "self_hosted" || p.Checker != nil {
		t.Fatalf("self plan %+v", p)
	}
	intel = true
	p, _ = r.Plan(ctx)
	if p.Kind != KindHosted || p.Engine.BSKGURL != "https://hosted" || p.Engine.Key() != "hk" || p.Engine.CacheKey != "hosted" {
		t.Fatalf("hosted plan %+v", p)
	}
	intel, key = false, ""
	if r.Active(ctx).Kind != KindBasic {
		t.Fatal("expected basic after removal")
	}
}
