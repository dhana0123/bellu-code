package bskgschema

import "testing"

func TestDeclarationShape(t *testing.T) {
	d := Declaration()
	if d.Source != SourceBSKG || len(d.Kinds) != 3 || len(d.Relations) != 2 {
		t.Fatalf("unexpected declaration: %s, %d kinds, %d relations", d.Source, len(d.Kinds), len(d.Relations))
	}
	for _, r := range d.Relations {
		if len(r.From) != 2 || r.From[0] != "package" || r.From[1] != "dependency" {
			t.Errorf("%s From = %v", r.Name, r.From)
		}
	}
}
