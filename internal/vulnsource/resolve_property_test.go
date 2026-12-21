package vulnsource

import (
	"context"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var wantLabels = map[Kind]string{
	KindHosted:     "Full · Hosted",
	KindSelfHosted: "Full · Self-hosted",
	KindBasic:      "Basic · OSV",
}

func expectedKind(intel bool, url string, key bool) Kind {
	if intel {
		return KindHosted
	}
	if strings.TrimSpace(url) != "" && key {
		return KindSelfHosted
	}
	return KindBasic
}

func genURL() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.Just(""),
		rapid.Just("   "),
		rapid.Just("\t\n"),
		rapid.StringMatching(`https://[a-z]{1,10}\.example/[a-z]{0,8}`),
		rapid.String(),
	)
}

// Feature: onboarding-and-vuln-sources, Property 1: Resolver precedence
// **Validates: Requirements 5.10, 8.1, 8.2, 8.3, 8.6**
func TestResolvePrecedenceProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := Inputs{
			IntelValid: rapid.Bool().Draw(t, "intel"),
			GraphURL:   genURL().Draw(t, "url"),
			GraphKey:   rapid.Bool().Draw(t, "key"),
		}
		want := expectedKind(in.IntelValid, in.GraphURL, in.GraphKey)
		got := Resolve(in)
		if got != want {
			t.Fatalf("Resolve(%+v) = %q, want %q", in, got, want)
		}
		if got.Label() != wantLabels[want] {
			t.Fatalf("label %q, want %q", got.Label(), wantLabels[want])
		}
	})
}

// Feature: onboarding-and-vuln-sources, Property 1: Resolver precedence
// **Validates: Requirements 5.10, 8.1, 8.2, 8.3, 8.6**
func TestResolverActiveMatchesResolveProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var r Resolver
		intel := rapid.Bool().Draw(t, "intel")
		url := genURL().Draw(t, "url")
		key := rapid.OneOf(rapid.Just(""), rapid.Just("  "), rapid.StringN(1, 20, -1)).Draw(t, "key")

		if rapid.Bool().Draw(t, "intelFn") {
			r.IntelValid = func() bool { return intel }
		} else {
			intel = false
		}
		if rapid.Bool().Draw(t, "urlFn") {
			r.GraphURL = func() string { return url }
		} else {
			url = ""
		}
		if rapid.Bool().Draw(t, "keyFn") {
			r.GraphKey = func() string { return key }
		} else {
			key = ""
		}

		want := expectedKind(intel, url, strings.TrimSpace(key) != "")
		got := r.Active(context.Background())
		if got.Kind != want || got.Label != wantLabels[want] {
			t.Fatalf("Active = %+v, want kind %q label %q", got, want, wantLabels[want])
		}
		if got.Kind != Resolve(Inputs{IntelValid: intel, GraphURL: url, GraphKey: strings.TrimSpace(key) != ""}) {
			t.Fatalf("Active disagrees with Resolve")
		}
	})
}

func TestResolverActiveNilFuncsIsBasic(t *testing.T) {
	got := (&Resolver{}).Active(context.Background())
	if got.Kind != KindBasic || got.Label != "Basic · OSV" {
		t.Fatalf("got %+v", got)
	}
}
