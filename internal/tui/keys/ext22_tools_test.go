package keys

import "testing"

func TestShowScriptDetailsHasNoDefaultChordInTheSessionContext(t *testing.T) {
	n := 0
	for _, b := range Defaults() {
		if b.Action == ActShowScriptDetails {
			n++
			if b.Ctx != CtxSession || len(b.Seqs) != 0 {
				t.Fatalf("binding %+v", b)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d default bindings", n)
	}
}
