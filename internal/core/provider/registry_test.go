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
