package modelpick

import (
	"errors"
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

var propProviders = []string{"pa", "pb", "pc"}

// drawFixture draws providers with or without keys and a catalog.
func drawFixture(t *rapid.T) fixture {
	f := fixture{creds: creds{}, keyed: propProviders}
	for _, id := range propProviders {
		f.creds[id] = rapid.Bool().Draw(t, "key_"+id)
	}
	n := rapid.IntRange(0, 8).Draw(t, "models")
	for i := 0; i < n; i++ {
		m := model(rapid.SampledFrom(propProviders).Draw(t, "provider"), fmt.Sprintf("m%d", i),
			rapid.SampledFrom([]string{"", "2024-01-01", "2025-06-01", "2025-06-02", "2026-02-01"}).Draw(t, "released"))
		m.Disabled = rapid.IntRange(0, 4).Draw(t, "disabled") == 0
		if rapid.IntRange(0, 4).Draw(t, "imageOnly") == 0 {
			m.Capabilities.Output = []string{"image"}
		}
		f.models = append(f.models, m)
	}
	return f
}

func candidates(f fixture) []catalog.Model {
	var out []catalog.Model
	for _, m := range f.models {
		if !m.Disabled && textModel(m) && f.creds[m.ProviderID] {
			out = append(out, m)
		}
	}
	return out
}

// Feature: bellu-agent-parity, Property 1: Default_Model follows the configured-then-newest rule
//
// **Validates: Requirements 2.1, 2.2, 2.3, 2.4**
func TestParityProperty1DefaultModelRule(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		f := drawFixture(rt)
		var cfgModel *catalog.Model
		if len(f.models) > 0 && rapid.Bool().Draw(rt, "configured") {
			m := f.models[rapid.IntRange(0, len(f.models)-1).Draw(rt, "configModel")]
			cfgModel = &m
			f.cfg = config.Config{Model: m.ProviderID + "/" + m.ID}
		}
		r := f.resolver(t)
		c1, err1 := r.Default()
		c2, err2 := r.Default()
		if c1 != c2 || !errors.Is(err1, err2) && err1 != err2 {
			rt.Fatalf("not deterministic: %+v %v / %+v %v", c1, err1, c2, err2)
		}
		if cfgModel != nil && f.creds[cfgModel.ProviderID] && !cfgModel.Disabled {
			if err1 != nil || c1.Source != SourceConfig || c1.ModelID != cfgModel.ID {
				rt.Fatalf("config model %s/%s not chosen: %+v %v", cfgModel.ProviderID, cfgModel.ID, c1, err1)
			}
			return
		}
		cands := candidates(f)
		if len(cands) == 0 {
			if !errors.Is(err1, ErrNoModel) {
				rt.Fatalf("no candidates, got %+v %v", c1, err1)
			}
			return
		}
		if err1 != nil || c1.Source != SourceFallback {
			rt.Fatalf("fallback: %+v %v", c1, err1)
		}
		var chosen *catalog.Model
		for i := range cands {
			if cands[i].ProviderID == c1.ProviderID && cands[i].ID == c1.ModelID {
				chosen = &cands[i]
			}
		}
		if chosen == nil {
			rt.Fatalf("chose %s, not a candidate", c1.Ref())
		}
		for _, m := range cands {
			if m.ReleaseDate > chosen.ReleaseDate {
				rt.Fatalf("chose %s (%q) but %s/%s is newer (%q)", c1.Ref(), chosen.ReleaseDate, m.ProviderID, m.ID, m.ReleaseDate)
			}
		}
	})
}

// Feature: bellu-agent-parity, Property 2: The model is resolved per turn unless the session names one
//
// **Validates: Requirements 2.5, 2.6, 2.7**
func TestParityProperty2PerTurnResolution(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		f := drawFixture(rt)
		if len(f.models) == 0 {
			f.models = []catalog.Model{model("pa", "only", "2025-01-01")}
		}
		pick := func(label string) catalog.Model {
			return f.models[rapid.IntRange(0, len(f.models)-1).Draw(rt, label)]
		}
		var sm *session.ModelRef
		if rapid.Bool().Draw(rt, "sessionModel") {
			m := pick("session")
			sm = &session.ModelRef{ProviderID: m.ProviderID, ModelID: m.ID}
		}
		agentModel := ""
		if rapid.Bool().Draw(rt, "agentModel") {
			m := pick("agent")
			agentModel = m.ProviderID + "/" + m.ID
		}
		r := f.resolver(t)
		ok := func(pid, mid string) bool {
			if !f.creds[pid] {
				return false
			}
			m, found := lookup(f.models, pid, mid)
			return !found || !m.Disabled
		}
		got, err := r.Turn(sm, agentModel)
		switch {
		case sm != nil:
			var ue *ErrUnavailable
			if ok(sm.ProviderID, sm.ModelID) {
				if err != nil || got.Source != SourceSession || got.ModelID != sm.ModelID {
					rt.Fatalf("session model: %+v %v", got, err)
				}
			} else if !errors.As(err, &ue) {
				rt.Fatalf("unavailable session model fell back to %+v %v", got, err)
			}
		case agentModel != "" && ok(SplitRefMust(agentModel)):
			if err != nil || got.Source != SourceAgent || got.Ref() != agentModel {
				rt.Fatalf("agent model: %+v %v", got, err)
			}
		default:
			want, werr := r.Default()
			if got != want || (err == nil) != (werr == nil) {
				rt.Fatalf("turn %+v %v, default %+v %v", got, err, want, werr)
			}
		}
		// Without a session model the choice follows the current inputs:
		// removing every key makes the next turn fail with ErrNoModel.
		if sm == nil {
			for id := range f.creds {
				f.creds[id] = false
			}
			if _, err := r.Turn(nil, agentModel); !errors.Is(err, ErrNoModel) {
				rt.Fatalf("after removing keys: %v", err)
			}
		}
	})
}

// SplitRefMust is SplitRef without the ok flag, for tests.
func SplitRefMust(ref string) (string, string) {
	p, m, _ := SplitRef(ref)
	return p, m
}
