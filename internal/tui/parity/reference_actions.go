package parity

import (
	_ "embed"
	"encoding/json"
)

//go:embed reference_actions.json
var referenceActionsJSON []byte

// ReferenceActions returns the action names of the reference TUI's keybinding
// configuration, in the order of its definition list (Requirement 21.98). The
// file holds names only. Three names that carry the reference product's name
// are stored with the prefix `product.` instead of that name; keys maps them
// to the same Bellu behavior as the other names.
func ReferenceActions() []string {
	var f struct {
		Actions []string `json:"actions"`
	}
	if err := json.Unmarshal(referenceActionsJSON, &f); err != nil {
		panic("parity: reference_actions.json: " + err.Error())
	}
	return f.Actions
}
