package session

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// Feature: tui-reference-consistency, Property: slash aliases never shadow Core commands
// **Validates: Requirements 5.3**
func TestPropSessionAliasNeverShadowsCoreCommand(t *testing.T) {
	aliases := keys.SlashAliases()
	termtest.Check(t, func(rt *rapid.T) {
		a := rapid.SampledFrom(aliases).Draw(rt, "alias")
		asCore := rapid.Bool().Draw(rt, "asCore")
		others := rapid.SliceOfNDistinct(rapid.StringMatching(`z[a-z]{1,6}`), 0, 5, func(s string) string { return s }).Draw(rt, "others")
		var items []composer.Item
		for _, n := range others {
			items = append(items, composer.Item{Name: n, Kind: "command"})
		}
		if asCore {
			items = append(items, composer.Item{Name: a.Name, Kind: "command"})
		}
		r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
		r.h.Send(composerui.SlashLoaded{Owner: composerui.OwnerSession, SessionID: "s1", Items: items})
		r.typ("/" + a.Name)
		r.esc() // close the popup so enter submits the typed text
		_, isAliasRun := r.v.ui.Alias(r.h.Model().Input().Text())
		if isAliasRun == asCore {
			rt.Fatalf("name %q asCore=%v: alias recognised=%v", a.Name, asCore, isAliasRun)
		}
		r.enter()
		if asCore {
			if !slices.Equal(r.api.prompts, []string{"/" + a.Name}) {
				rt.Fatalf("Core command %q not sent: prompts %v", a.Name, r.api.prompts)
			}
		} else if len(r.api.prompts) != 0 {
			rt.Fatalf("alias %q sent to the Core: %v", a.Name, r.api.prompts)
		}
	})
}
