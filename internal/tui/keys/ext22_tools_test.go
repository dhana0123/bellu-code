package keys

import "testing"

func TestShowScriptDetailsIsBoundInTheSessionContext(t *testing.T) {
	n := 0
	for _, b := range Defaults() {
		if b.Action == ActShowScriptDetails {
			n++
			if b.Ctx != CtxSession || len(b.Seqs) != 1 || !b.Seqs[0].Leader {
				t.Fatalf("binding %+v", b)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d default bindings", n)
	}
}
