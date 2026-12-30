package composerui

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// AliasKind is the Item kind of a Slash_Alias in the autocomplete list.
const AliasKind = "alias"

// MergeAliases returns the Core commands followed by the Slash_Aliases. An
// alias whose name a Core command already uses is left out, so the Core
// command wins (Requirement 5.3, Deviation D13).
func MergeAliases(core []composer.Item) []composer.Item {
	taken := map[string]bool{}
	out := append([]composer.Item(nil), core...)
	for _, it := range core {
		taken[strings.ToLower(it.Name)] = true
	}
	for _, a := range keys.SlashAliases() {
		if taken[a.Name] {
			continue
		}
		out = append(out, composer.Item{Name: a.Name, Detail: keys.SlashAliasDetail(a), Kind: AliasKind})
	}
	return out
}

// Alias reports the palette action text runs when it is a Slash_Alias: it
// starts with a slash and its name is in the list of the autocomplete as an
// alias, which a Core command of the same name keeps out.
func (u *UI) Alias(text string) (keys.Action, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", false
	}
	rest := text[1:]
	name := rest
	if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
		name = rest[:i]
	}
	for _, it := range u.slashItems {
		if it.Kind == AliasKind && strings.EqualFold(it.Name, name) {
			return keys.SlashAliasAction(name)
		}
	}
	return "", false
}
