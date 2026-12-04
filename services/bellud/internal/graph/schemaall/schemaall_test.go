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
	if len(r.Kinds()) != 54 || len(r.Relations()) != 115 {
		t.Fatalf("got %d kinds, %d relations", len(r.Kinds()), len(r.Relations()))
	}
}
