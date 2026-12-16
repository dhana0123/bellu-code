package schemaall

import (
	"slices"
	"testing"
)

func TestDefaultMergesAndKeepsIdentityOrder(t *testing.T) {
	r, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if r2, _ := Default(); r2 != r {
		t.Fatal("Default must return the same registry")
	}
	k, ok := r.Kind("aws_sg_rule")
	if !ok || !slices.Equal(k.Identity, []string{"connection", "sg", "rule_id"}) {
		t.Fatalf("aws_sg_rule = %+v, %v", k, ok)
	}
	if len(r.Kinds()) != 57 || len(r.Relations()) != 120 {
		t.Fatalf("got %d kinds, %d relations", len(r.Kinds()), len(r.Relations()))
	}
	for _, k := range []string{"cve", "advisory", "bskg_lookup"} {
		if _, ok := r.Kind(k); !ok {
			t.Errorf("kind %s missing", k)
		}
	}
	for _, n := range []string{"has_vulnerability", "looked_up"} {
		if _, ok := r.Relation(n); !ok {
			t.Errorf("relation %s missing", n)
		}
	}
}
