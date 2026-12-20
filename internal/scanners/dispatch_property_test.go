package scanners

import (
	"context"
	"testing"

	"pgregory.net/rapid"
)

// dispAdapter applies to exactly one target type; id tells adapters apart.
type dispAdapter struct {
	kind Kind
	typ  TargetType
	id   int
}

func (a dispAdapter) Kind() Kind                                     { return a.kind }
func (a dispAdapter) Info() Info                                     { return Info{Name: "disp", Version: "1"} }
func (a dispAdapter) Applies(t TargetType) bool                      { return t == a.typ }
func (a dispAdapter) Digest(context.Context, Target) (string, error) { return "", nil }
func (a dispAdapter) Run(context.Context, Target, Sink) error        { return nil }

// Feature: retire-legacy-scanners, Property 4: Dispatch by kind and target
//
// **Validates: Requirements 5.5**
func TestProperty_DispatchByKindAndTarget(t *testing.T) {
	kinds := []Kind{KindSecret, KindDataClassification, KindCode}
	rapid.Check(t, func(t *rapid.T) {
		// One adapter per chosen (kind, target type) pair.
		var want []dispAdapter
		for _, k := range kinds {
			for _, typ := range allTargetTypes {
				if rapid.Bool().Draw(t, "has") {
					want = append(want, dispAdapter{kind: k, typ: typ, id: len(want)})
				}
			}
		}
		// Register in an arbitrary order.
		m := &Manager{adapters: map[Kind][]Adapter{}}
		for _, i := range rapid.Permutation(want).Draw(t, "order") {
			m.Register(i)
		}
		for _, k := range kinds {
			for _, typ := range allTargetTypes {
				got, ok := m.adapterFor(k, typ)
				var exp *dispAdapter
				for i := range want {
					if want[i].kind == k && want[i].typ == typ {
						exp = &want[i]
					}
				}
				if exp == nil {
					if ok {
						t.Fatalf("(%s,%s): got adapter %v, want none", k, typ, got)
					}
					continue
				}
				if !ok || got.(dispAdapter) != *exp {
					t.Fatalf("(%s,%s): got %v ok=%v, want %v", k, typ, got, ok, *exp)
				}
			}
		}
	})
}

// Registering a second adapter for the same kind and target type replaces the first.
func TestRegisterReplacesSameKindAndTarget(t *testing.T) {
	m := &Manager{adapters: map[Kind][]Adapter{}}
	m.Register(dispAdapter{KindDataClassification, TargetCloudAccount, 1},
		dispAdapter{KindDataClassification, TargetRepository, 2})
	m.Register(dispAdapter{KindDataClassification, TargetRepository, 3})
	if a, _ := m.adapterFor(KindDataClassification, TargetRepository); a.(dispAdapter).id != 3 {
		t.Fatalf("repository adapter %v, want id 3", a)
	}
	if a, _ := m.adapterFor(KindDataClassification, TargetCloudAccount); a.(dispAdapter).id != 1 {
		t.Fatalf("cloud adapter %v, want id 1", a)
	}
}
