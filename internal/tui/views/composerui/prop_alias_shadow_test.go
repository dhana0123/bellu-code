package composerui

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: tui-reference-consistency, Property: slash aliases never shadow Core commands
// **Validates: Requirements 5.3**
func TestPropAliasNeverShadowsCoreCommand(t *testing.T) {
	aliases := keys.SlashAliases()
	termtest.Check(t, func(rt *rapid.T) {
		aliasNames := make([]string, len(aliases))
		isAlias := map[string]bool{}
		for i, a := range aliases {
			aliasNames[i] = a.Name
			isAlias[a.Name] = true
		}
		core := rapid.SliceOfNDistinct(rapid.OneOf(
			rapid.SampledFrom(aliasNames),
			rapid.StringMatching(`[a-z][a-z0-9-]{0,8}`),
		), 0, 20, func(s string) string { return s }).Draw(rt, "core")

		var items []composer.Item
		isCore := map[string]bool{}
		for _, n := range core {
			isCore[n] = true
			items = append(items, composer.Item{Name: n, Kind: "command"})
		}
		got := MergeAliases(items)

		count := map[string]int{}
		kind := map[string]string{}
		for _, it := range got {
			count[strings.ToLower(it.Name)]++
			kind[strings.ToLower(it.Name)] = it.Kind
		}
		for n, c := range count {
			if c != 1 {
				rt.Fatalf("name %q listed %d times", n, c)
			}
		}
		for _, n := range core {
			if kind[n] == AliasKind {
				rt.Fatalf("Core command %q shown as alias", n)
			}
		}
		for n := range isAlias {
			switch {
			case isCore[n] && kind[n] == AliasKind:
				rt.Fatalf("alias %q shadows a Core command", n)
			case !isCore[n] && count[n] != 1:
				rt.Fatalf("alias %q listed %d times", n, count[n])
			}
		}
	})
}
