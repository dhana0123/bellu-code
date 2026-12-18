package catalog

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

func TestSetLive(t *testing.T) {
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	count := func(pid string) int {
		n := 0
		for _, m := range c.Models(nil) {
			if m.ProviderID == pid {
				n++
			}
		}
		return n
	}
	base := len(c.Models(nil))

	c.SetLive("ollama", "Ollama", []Model{{ID: "llama3.2", Limit: Limit{Context: 8192}}, {ID: ""}})
	if count("ollama") != 1 || len(c.Models(nil)) != base+1 {
		t.Fatalf("live model not listed once: %d", count("ollama"))
	}
	found := false
	for _, p := range c.Providers(nil) {
		if p.ID == "ollama" && p.Name == "Ollama" {
			found = true
		}
	}
	if !found {
		t.Error("live provider missing from Providers")
	}

	// Config overrides apply to live models too.
	off := true
	ms := c.Models(map[string]config.Provider{"ollama": {Models: map[string]config.ModelOverride{"llama3.2": {Disabled: &off}}}})
	for _, m := range ms {
		if m.ProviderID == "ollama" && (!m.Disabled || m.Name != "llama3.2" || m.Limit.Context != 8192) {
			t.Errorf("override not applied: %+v", m)
		}
	}

	c.SetLive("ollama", "Ollama", nil)
	if count("ollama") != 0 || len(c.Models(nil)) != base {
		t.Fatal("empty list kept the live models")
	}
}

// A model the catalog knows keeps the catalog's details when a server
// lists it.
func TestSetLiveKeepsCatalogDetails(t *testing.T) {
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	var known Model
	for pid, p := range c.Snapshot() {
		for _, m := range p.Models {
			known, known.ProviderID = m, pid
			break
		}
		break
	}
	c.SetLive(known.ProviderID, "", []Model{{ID: known.ID}})
	ms := c.Models(nil)
	n := 0
	for _, m := range ms {
		if m.ProviderID == known.ProviderID {
			n++
			if m.Name != known.Name || m.Limit != known.Limit {
				t.Errorf("details lost: %+v, want %+v", m, known)
			}
		}
	}
	if n != 1 {
		t.Errorf("live list did not replace the provider's models: %d", n)
	}
}
