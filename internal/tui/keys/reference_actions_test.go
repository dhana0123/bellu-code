package keys

import (
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/parity"
)

func TestReferenceActionsAreAllRegistered(t *testing.T) {
	names := parity.ReferenceActions()
	if len(names) == 0 {
		t.Fatal("reference_actions.json lists no action")
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			t.Errorf("%s is listed twice", n)
		}
		seen[n] = true
		if !Known(Action(n)) {
			t.Errorf("%s is not accepted as an action", n)
		}
	}
	if got := RegisteredReferenceCount(); got < len(names) {
		t.Fatalf("%d registered reference actions, %d names", got, len(names))
	}
}

func TestReferenceActionsStoreNoProductName(t *testing.T) {
	re := regexp.MustCompile("(?i)open[ _.-]?" + "code")
	for _, n := range parity.ReferenceActions() {
		if re.MatchString(n) {
			t.Errorf("%q carries the reference product name", n)
		}
	}
}

func TestEveryAliasTargetsARegisteredAction(t *testing.T) {
	for name, target := range refAlias {
		if !refSet()[name] {
			t.Errorf("alias %s is not a reference name", name)
		}
		if !nativeKnown(target) {
			t.Errorf("alias %s targets %s, which is not registered", name, target)
		}
		if nativeKnown(Action(name)) {
			t.Errorf("alias %s is also a Bellu action id", name)
		}
	}
}

func TestUnavailableActionsAreHiddenFromPaletteAndHelp(t *testing.T) {
	un := UnavailableActions()
	if len(un) == 0 {
		t.Fatal("no unavailable action")
	}
	for _, a := range un {
		for _, it := range Palette(Resolved{}, "").Items {
			if it.Action == a {
				t.Errorf("palette lists %s", a)
			}
		}
		for _, h := range Help(Resolved{}) {
			if h.Action == a {
				t.Errorf("help lists %s", a)
			}
		}
	}
	for _, a := range []Action{"plugins.list", "app.debug", "media.pip.toggle", "product.debug"} {
		if !Unavailable(a) {
			t.Errorf("%s should be unavailable", a)
		}
	}
	if !strings.HasPrefix(UnavailableText("plugins.list"), "Not available in Bellu Code: plugins.list") {
		t.Fatal(UnavailableText("plugins.list"))
	}
}

func TestAliasBindingBindsTheBelluAction(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{"command.palette.show": {"alt+p"}})
	if len(diags) != 0 || r.Display(ActPalette) != "alt+p" {
		t.Fatalf("palette key %q, diagnostics %v", r.Display(ActPalette), diags)
	}
	// A binding written for the Bellu action wins over its alias.
	r, _ = Resolve(Defaults(), map[Action][]string{"command.palette.show": {"alt+p"}, ActPalette: {"alt+o"}})
	if r.Display(ActPalette) != "alt+o" {
		t.Fatalf("palette key %q", r.Display(ActPalette))
	}
}

func TestBindingAnUnavailableActionIsAccepted(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{"plugins.list": {"alt+9"}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	seq, _ := ParseSeq("alt+9")
	if a, ok := r.Lookup(CtxHome, seq); !ok || a != "plugins.list" {
		t.Fatalf("alt+9 runs %q", a)
	}
	// A key that a Bellu action holds is a conflict, and the Bellu action keeps it.
	r, diags = Resolve(Defaults(), map[Action][]string{"plugins.list": {"ctrl+t"}})
	if len(diags) != 1 || diags[0].Kind != Conflict {
		t.Fatalf("diagnostics %v", diags)
	}
	if a, _ := r.Lookup(CtxGlobal, mustSeq("ctrl+t")); a != ActVariantCycle {
		t.Fatalf("ctrl+t runs %q", a)
	}
}
