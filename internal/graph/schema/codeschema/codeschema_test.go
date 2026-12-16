package codeschema

import (
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/graph/schema"
)

func TestDeclarationShape(t *testing.T) {
	d := Declaration()
	if len(d.Kinds) != 5 || len(d.Relations) != 13 {
		t.Fatalf("got %d kinds, %d relations", len(d.Kinds), len(d.Relations))
	}
	for _, k := range d.Kinds {
		for _, a := range k.Identity {
			if schema.IsSecretName(a) || a == "data" {
				t.Errorf("%s: attribute %q is a redaction name", k.Name, a)
			}
		}
	}
	for _, r := range d.Relations {
		if (r.Name == RelContains || r.Name == RelReachableFrom || r.Name == RelSupersedes || r.Name == RelAffects) != (r.Direction == schema.Forward) {
			t.Errorf("%s: unexpected direction %s", r.Name, r.Direction)
		}
	}
}

func TestSetConflictAndDirection(t *testing.T) {
	s := NewSet()
	k := kinds()[0]
	if err := s.RegisterKind(k); err != nil {
		t.Fatalf("identical re-registration: %v", err)
	}
	k.Identity = []string{"id"}
	if err := s.RegisterKind(k); !errors.Is(err, ErrNameConflict) {
		t.Fatalf("want ErrNameConflict, got %v", err)
	}
	if got := s.kinds[KindSymbol].Identity; len(got) != 3 {
		t.Fatalf("existing registration changed: %v", got)
	}
	r := relations()[0]
	r.Direction = schema.Forward
	if err := s.RegisterRelation(r); !errors.Is(err, ErrNameConflict) {
		t.Fatalf("want ErrNameConflict, got %v", err)
	}
	if err := s.CheckRelation(RelDefinedIn, KindSymbol, KindFile); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckRelation(RelDefinedIn, KindFile, KindSymbol); !errors.Is(err, ErrDirectionMismatch) {
		t.Fatalf("want ErrDirectionMismatch, got %v", err)
	}
}

func TestAdditiveCodeGraphDeclarations(t *testing.T) {
	s := NewSet()
	ok := [][3]string{
		{RelContains, KindFile, KindSymbol},
		{RelContains, KindSymbol, KindSymbol},
		{RelInherits, KindSymbol, KindSymbol},
		{RelImplements, KindSymbol, KindSymbol},
		{RelImports, KindFile, "dependency"},
		{RelImports, KindFile, KindFile},
		{RelImports, KindFile, "package"},
		{RelInCommunity, KindFile, KindCommunity},
		{RelInCommunity, KindSymbol, KindCommunity},
	}
	for _, c := range ok {
		if err := s.CheckRelation(c[0], c[1], c[2]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := [][3]string{
		{RelContains, KindSymbol, KindFile},
		{RelContains, KindCommunity, KindSymbol},
		{RelInherits, KindFile, KindSymbol},
		{RelImplements, KindSymbol, KindFile},
		{RelImports, KindSymbol, "dependency"},
		{RelInCommunity, KindPackage, KindCommunity},
	}
	for _, c := range bad {
		if err := s.CheckRelation(c[0], c[1], c[2]); !errors.Is(err, ErrDirectionMismatch) {
			t.Errorf("%v: want ErrDirectionMismatch, got %v", c, err)
		}
	}
}
