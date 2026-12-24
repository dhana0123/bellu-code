package modelpick

import (
	"slices"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

func infoResolver(models ...catalog.Model) *Resolver {
	return New(Inputs{Models: func(config.Config) []catalog.Model { return models }})
}

func TestInfoConvertsSupportsAndPackage(t *testing.T) {
	mx := 8000
	m := catalog.Model{ProviderID: "acme", ID: "r1", ReasoningField: "reasoning_content", MaxTokensField: "max_tokens"}
	m.Capabilities.Reasoning = true
	m.Route.NPM = "@ai-sdk/openai-compatible"
	m.Supports = []catalog.Support{{Type: "effort", Values: []string{"low", "high"}, HasValues: true}, {Type: "budget_tokens", Max: &mx}}
	info := infoResolver(m).Info("acme", "r1")
	if info == nil || info.Package != variant.PkgOpenAICompatible {
		t.Fatalf("info = %+v", info)
	}
	if info.ReasoningField != "reasoning_content" || info.MaxTokensField != "max_tokens" {
		t.Fatalf("fields = %+v", info)
	}
	if len(info.Supports) != 2 || info.Supports[0].Type != provider.SupportEffort || !info.Supports[0].HasValues ||
		!slices.Equal(info.Supports[0].Values, []string{"low", "high"}) || info.Supports[1].Max == nil || *info.Supports[1].Max != 8000 {
		t.Fatalf("supports = %+v", info.Supports)
	}
	if got := infoResolver(m).Efforts("acme", "r1"); !slices.Equal(got, []provider.Effort{provider.EffortLow, provider.EffortHigh}) {
		t.Fatalf("efforts = %v", got)
	}
}

func TestInfoDedicatedProviderWithoutNPM(t *testing.T) {
	m := catalog.Model{ProviderID: "anthropic", ID: "claude-sonnet-4-6"}
	m.Capabilities.Reasoning = true
	r := infoResolver(m)
	info := r.Info("anthropic", "claude-sonnet-4-6")
	if info.Package != variant.PkgAnthropic || info.Supports != nil {
		t.Fatalf("info = %+v", info)
	}
	got := r.Efforts("anthropic", "claude-sonnet-4-6")
	for _, e := range []provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh} {
		if !slices.Contains(got, e) {
			t.Fatalf("efforts %v lack %v", got, e)
		}
	}
	if r.DefaultEffort("anthropic", "claude-sonnet-4-6") != provider.EffortMedium {
		t.Fatal("default effort not medium")
	}
}

func TestEffortsToggleAndNonReasoning(t *testing.T) {
	tg := catalog.Model{ProviderID: "anthropic", ID: "claude-sonnet-4-5"}
	tg.Capabilities.Reasoning, tg.Limit.Output = true, 64000
	tg.Supports = []catalog.Support{{Type: "toggle"}}
	plain := catalog.Model{ProviderID: "acme", ID: "p"}
	r := infoResolver(tg, plain)
	if got := r.Efforts("anthropic", "claude-sonnet-4-5"); !slices.Equal(got, []provider.Effort{provider.EffortOff, provider.EffortMedium}) {
		t.Fatalf("toggle = %v", got)
	}
	if got := r.Efforts("acme", "p"); got == nil || len(got) != 0 {
		t.Fatalf("non-reasoning = %v", got)
	}
	if got := r.Efforts("acme", "missing"); got == nil || len(got) != 0 {
		t.Fatalf("unknown = %v", got)
	}
}
