package provider_test

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
)

func TestRegistry(t *testing.T) {
	r := provider.NewRegistry()
	if err := r.Register(openrouter.New(openrouter.Config{})); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(fake.New()); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(fake.New()); err == nil {
		t.Fatal("duplicate accepted")
	}
	if p, ok := r.Get("fake"); !ok || p.ID() != "fake" {
		t.Fatal("get")
	}
	if _, ok := r.Get("none"); ok {
		t.Fatal("unexpected")
	}
	if ids := r.IDs(); len(ids) != 2 || ids[0] != "fake" || ids[1] != "openrouter" {
		t.Fatalf("%v", ids)
	}
}

func TestRegistryFallback(t *testing.T) {
	r := provider.NewRegistry()
	_ = r.Register(fake.New())
	r.SetFallback(func(id string) (provider.Provider, bool) {
		if id == "fake" || id == "dyn" {
			return openrouter.New(openrouter.Config{}), true
		}
		return nil, false
	})
	if p, _ := r.Get("fake"); p.ID() != "fake" {
		t.Fatal("registered provider must win over fallback")
	}
	if _, ok := r.Get("dyn"); !ok {
		t.Fatal("fallback not used for unknown id")
	}
	if _, ok := r.Get("zzz"); ok {
		t.Fatal("unexpected")
	}
	if ids := r.IDs(); len(ids) != 1 || ids[0] != "fake" {
		t.Fatalf("IDs %v", ids)
	}
	if ids := r.Available(func(string) bool { return true }); len(ids) != 1 {
		t.Fatalf("Available %v", ids)
	}
}
