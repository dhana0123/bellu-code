package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// KindVariant is the dialog kind of the variant list (Requirement 21.52).
const KindVariant store.DialogKind = "variant"

// DefaultVariant is the title of the variant that sends no reasoning level.
const DefaultVariant = "Default"

// VariantChosen reports the variant picked in the variant dialog. An empty
// Effort is the default variant. The app applies it like the variant-cycle key.
type VariantChosen struct{ Effort string }

// normVariant maps the default spellings to "".
func normVariant(level string) string {
	if l := strings.ToLower(strings.TrimSpace(level)); l == "" || l == "default" {
		return ""
	}
	return level
}

// VariantLevels returns the reasoning levels of a model in Core order, without
// the default spellings and duplicates.
func VariantLevels(m wire.ModelEntry) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range m.Efforts {
		if normVariant(l) == "" || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return out
}

// NextVariant returns the variant after cur in the order default, then each
// level in Core order, then default again (Requirement 21.51). A cur that is
// not one of the levels counts as the default. With no level it returns "".
func NextVariant(levels []string, cur string) string {
	if len(levels) == 0 {
		return ""
	}
	cur = normVariant(cur)
	if cur == "" {
		return levels[0]
	}
	for i, l := range levels {
		if l == cur {
			if i+1 < len(levels) {
				return levels[i+1]
			}
			return ""
		}
	}
	return levels[0]
}

// VariantLabel is the name of a variant for toasts and the list.
func VariantLabel(effort string) string {
	if normVariant(effort) == "" {
		return DefaultVariant
	}
	return effort
}

// CurrentModel returns the catalog entry of the model the next prompt uses, and
// the name to show for it.
func CurrentModel(st store.State) (wire.ModelEntry, string, bool) {
	ref := st.Selection.Model
	for _, m := range st.Models.Models {
		if m.ProviderID == ref.ProviderID && m.ModelID == ref.ModelID {
			name := m.Name
			if name == "" {
				name = m.ModelID
			}
			return m, name, true
		}
	}
	name := ref.ModelID
	if name == "" {
		name = "the current model"
	}
	return wire.ModelEntry{}, name, false
}

// VariantList is the dialog `Select variant`: Default and every supported level
// of the current model, with the current one marked (Requirement 21.52).
type VariantList struct {
	list pickList
}

// NewVariantList builds the list for the model of the state.
func NewVariantList(st store.State) *VariantList {
	d := &VariantList{}
	m, _, _ := CurrentModel(st)
	cur := normVariant(st.Selection.Effort)
	rows := []listRow{{ID: "", Title: DefaultVariant, Mark: cur == ""}}
	for _, l := range VariantLevels(m) {
		rows = append(rows, listRow{ID: l, Title: l, Mark: cur == l})
	}
	d.list.Empty = "No variants"
	d.list.setRows(rows)
	for i, r := range rows {
		if r.Mark {
			d.list.cursor = i
		}
	}
	return d
}

// Key implements Dialog.
func (d *VariantList) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: VariantChosen{Effort: r.ID}}
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *VariantList) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: VariantChosen{Effort: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *VariantList) Render(w, h int) []string {
	return frame("Select variant", d.list.lines(w, h-2), "enter select  esc cancel", w, h)
}

func init() {
	Register(KindVariant, func(env Env, _ store.DialogState) *Entry {
		return &Entry{Dialog: NewVariantList(env.State), Done: func(_ Env, r Result) Followup {
			if v, ok := r.Value.(VariantChosen); ok && r.Accepted {
				return Followup{Msgs: []any{v}}
			}
			return Followup{}
		}}
	})
}
