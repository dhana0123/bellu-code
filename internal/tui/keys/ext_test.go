package keys

import "testing"

func resetGroups(t *testing.T) {
	t.Helper()
	extReg.mu.Lock()
	g, ids := extReg.groups, extReg.ids
	extReg.groups, extReg.ids = map[string]extGroup{}, map[Action]string{}
	extReg.mu.Unlock()
	t.Cleanup(func() { extReg.mu.Lock(); extReg.groups, extReg.ids = g, ids; extReg.mu.Unlock() })
}

func TestRegisterGroupOrderAndDefaults(t *testing.T) {
	resetGroups(t)
	base := len(Registry())
	RegisterGroupPriority(5, "b", []ExtAction{{ID: "x.b", Title: "B action", Key: "<leader>X"}})
	RegisterGroupPriority(1, "z", []ExtAction{{ID: "x.z", Title: "Z action", Ctx: CtxSession, Key: "ctrl+k", Hidden: true}})
	RegisterGroup("a", []ExtAction{{ID: "x.a", Title: "A action"}})
	reg := Registry()
	if len(reg) != base+3 {
		t.Fatalf("registry has %d, want %d", len(reg), base+3)
	}
	var got []Action
	for _, i := range reg[base:] {
		got = append(got, i.Action)
	}
	if got[0] != "x.a" || got[1] != "x.z" || got[2] != "x.b" {
		t.Fatalf("order %v", got)
	}
	if !Known("x.z") || Title("x.b") != "B action" || !Hidden("x.z") || Hidden("x.b") {
		t.Fatal("known, title or hidden wrong")
	}
	res, diags := Resolve(Defaults(), nil)
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if res.Display("x.z") == "" || res.Display("x.a") != "" {
		t.Fatalf("bindings: z=%q a=%q", res.Display("x.z"), res.Display("x.a"))
	}
	for _, it := range Palette(res, "").Items {
		if it.Action == "x.z" {
			t.Fatal("hidden action in palette")
		}
	}
}

func TestRegisterGroupPanics(t *testing.T) {
	resetGroups(t)
	RegisterGroup("g", []ExtAction{{ID: "x.g", Title: "G"}})
	for name, f := range map[string]func(){
		"dup group":   func() { RegisterGroup("g", nil) },
		"dup action":  func() { RegisterGroup("h", []ExtAction{{ID: "x.g", Title: "G"}}) },
		"builtin":     func() { RegisterGroup("i", []ExtAction{{ID: ActExit, Title: "E"}}) },
		"bad key":     func() { RegisterGroup("j", []ExtAction{{ID: "x.j", Title: "J", Key: "<<"}}) },
		"empty title": func() { RegisterGroup("k", []ExtAction{{ID: "x.k"}}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected a panic", name)
				}
			}()
			f()
		}()
	}
}
