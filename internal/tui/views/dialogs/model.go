package dialogs

import (
	"fmt"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Group names of the model dialog.
const (
	GroupFavorites = "Favorites"
	GroupRecent    = "Recent"
)

func modelKey(r wire.ModelRef) string { return r.ProviderID + "/" + r.ModelID }

// ModelDialog lists the models in the groups Favorites, Recent (at most
// store.MaxRecentModels, none of them a favorite) and then the remaining models
// by provider, with a case-insensitive search over provider and model name
// (Requirements 6.3 to 6.5). It also holds the effort control (6.9, 6.10), the
// favorite toggle that the Core confirms (6.12, 6.13) and a retry for a failed
// load (6.15).
type ModelDialog struct {
	emitter
	list      pickList
	providers []wire.ProviderEntry
	models    []wire.ModelEntry
	favs      map[wire.ModelRef]bool
	recent    []wire.ModelRef
	cur       wire.ModelRef
	effort    string
	loading   bool
	err       string
	pending   map[wire.ModelRef]bool
	byKey     map[string]wire.ModelEntry
	extra     int // lines above the list in the last render

	// Effort control: set while the levels of one model are listed.
	effortOf     *wire.ModelEntry
	effortCursor int
}

// NewModelDialog creates the dialog from the catalog the state already holds
// and asks the app to load a fresh one.
func NewModelDialog(st store.State) *ModelDialog {
	d := &ModelDialog{
		providers: st.Models.Providers,
		models:    st.Models.Models,
		favs:      map[wire.ModelRef]bool{},
		recent:    st.Recent,
		cur:       st.Selection.Model,
		effort:    st.Selection.Effort,
		pending:   map[wire.ModelRef]bool{},
		loading:   true,
	}
	for r, on := range st.Favorites {
		if on {
			d.favs[r] = true
		}
	}
	d.list.Empty = "No models match"
	d.rebuild()
	d.effect(EffLoadModels)
	return d
}

// Filter returns the search text.
func (d *ModelDialog) Filter() string { return d.list.filter }

// Error returns the load error shown in the dialog, "" when none.
func (d *ModelDialog) Error() string { return d.err }

// Favorites returns the models shown in the Favorites group.
func (d *ModelDialog) Favorites() []wire.ModelRef {
	var out []wire.ModelRef
	for _, m := range d.models {
		r := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
		if d.favs[r] {
			out = append(out, r)
		}
	}
	return out
}

// Visible returns the visible rows as "group<TAB>provider/model" strings.
func (d *ModelDialog) Visible() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.Group+"\t"+r.ID)
	}
	return out
}

func (d *ModelDialog) providerName(id string) string {
	for _, p := range d.providers {
		if p.ID == id && p.Name != "" {
			return p.Name
		}
	}
	return id
}

func (d *ModelDialog) rebuild() {
	d.byKey = map[string]wire.ModelEntry{}
	for _, m := range d.models {
		d.byKey[modelKey(wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID})] = m
	}
	row := func(group string, m wire.ModelEntry, hint bool) listRow {
		ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
		name := m.Name
		if name == "" {
			name = m.ModelID
		}
		pn := d.providerName(m.ProviderID)
		r := listRow{ID: modelKey(ref), Title: name, Group: group, Mark: ref == d.cur, Fields: []string{pn, name}}
		if hint {
			r.Hint = pn
		}
		if d.pending[ref] {
			r.Hint = "saving…"
		}
		return r
	}
	var rows []listRow
	shown := map[wire.ModelRef]bool{}
	for _, m := range d.models {
		ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
		if d.favs[ref] {
			rows = append(rows, row(GroupFavorites, m, true))
			shown[ref] = true
		}
	}
	n := 0
	for _, ref := range d.recent {
		if n >= store.MaxRecentModels {
			break
		}
		m, ok := d.byKey[modelKey(ref)]
		if !ok || d.favs[ref] || shown[ref] {
			continue
		}
		rows = append(rows, row(GroupRecent, m, true))
		shown[ref] = true
		n++
	}
	var order []string
	seen := map[string]bool{}
	for _, p := range d.providers {
		if !seen[p.ID] {
			seen[p.ID] = true
			order = append(order, p.ID)
		}
	}
	for _, m := range d.models {
		if !seen[m.ProviderID] {
			seen[m.ProviderID] = true
			order = append(order, m.ProviderID)
		}
	}
	for _, pid := range order {
		for _, m := range d.models {
			ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
			if m.ProviderID == pid && !shown[ref] {
				rows = append(rows, row(d.providerName(pid), m, false))
			}
		}
	}
	d.list.setRows(rows)
}

func (d *ModelDialog) load() {
	d.loading, d.err = true, ""
	d.effect(EffLoadModels)
}

// Key implements Dialog.
func (d *ModelDialog) Key(k Key) Result {
	if d.effortOf != nil {
		return d.effortKey(k)
	}
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("ctrl+r"):
		d.load()
	case k.Is("ctrl+f"):
		d.toggleFavorite()
	case k.Is("ctrl+o"):
		// Provider shortcut: connect a provider on top of the model list.
		d.emit(store.DialogOpened{Dialog: store.DialogState{Kind: KindProvider}})
	case k.Is("ctrl+e"):
		if r, ok := d.list.cur(); ok {
			m := d.byKey[r.ID]
			d.effortOf, d.effortCursor = &m, 0
			for i, l := range m.Efforts {
				if l == d.effort && d.cur == (wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}) {
					d.effortCursor = i
				}
			}
		}
	case k.Is("enter"):
		r, ok := d.list.cur()
		if !ok {
			if d.err != "" {
				d.load() // enter on an empty failed list retries
			}
			return Result{}
		}
		return d.choose(r)
	default:
		d.list.key(k)
	}
	return Result{}
}

func (d *ModelDialog) choose(r listRow) Result {
	m := d.byKey[r.ID]
	ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
	fb := store.NearestEffort(m.Efforts, d.effort)
	return Result{Done: true, Accepted: true, Value: ModelChoice{Ref: ref, Effort: fb.Level, Notice: fb.Notice}}
}

func (d *ModelDialog) toggleFavorite() {
	r, ok := d.list.cur()
	if !ok {
		return
	}
	m := d.byKey[r.ID]
	ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
	if d.pending[ref] {
		return
	}
	d.pending[ref] = true
	d.rebuild()
	d.effect(EffToggleFavorite, "provider_id", ref.ProviderID, "model_id", ref.ModelID, "on", fmt.Sprint(!d.favs[ref]))
}

func (d *ModelDialog) effortKey(k Key) Result {
	levels := d.effortOf.Efforts
	switch {
	case k.Cancel():
		d.effortOf = nil // back to the model list
	case k.Is("up"), k.Is("ctrl+p"):
		if n := len(levels); n > 0 {
			d.effortCursor = (d.effortCursor - 1 + n) % n
		}
	case k.Is("down"), k.Is("ctrl+n"):
		if n := len(levels); n > 0 {
			d.effortCursor = (d.effortCursor + 1) % n
		}
	case k.Is("enter"):
		if len(levels) == 0 {
			d.effortOf = nil
			return Result{}
		}
		m := *d.effortOf
		ref := wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
		return Result{Done: true, Accepted: true, Value: ModelChoice{Ref: ref, Effort: levels[d.effortCursor]}}
	}
	return Result{}
}

// Update implements Updater.
func (d *ModelDialog) Update(msg any) Result {
	switch v := msg.(type) {
	case ModelsLoaded:
		d.loading, d.err = false, ""
		d.providers, d.models = v.Providers, v.Models
		if v.FavoritesKnown {
			d.favs = map[wire.ModelRef]bool{}
			for _, r := range v.Favorites {
				d.favs[r] = true
			}
		}
		d.rebuild()
	case ModelsFailed:
		d.loading = false
		d.err = v.Err
	case FavoriteResult:
		delete(d.pending, v.Ref)
		if v.Err != "" {
			d.toast(store.ToastError, "Could not save the favorite: "+v.Err)
		} else if v.Favorites != nil {
			d.favs = map[wire.ModelRef]bool{}
			for _, r := range v.Favorites {
				d.favs[r] = true
			}
		} else if v.On {
			d.favs[v.Ref] = true
		} else {
			delete(d.favs, v.Ref)
		}
		d.rebuild()
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *ModelDialog) Mouse(m Mouse) Result {
	if d.effortOf != nil {
		return Result{}
	}
	m.Y -= d.extra
	if r, ok := d.list.mouse(m); ok {
		return d.choose(r)
	}
	return Result{}
}

// Render implements Dialog.
func (d *ModelDialog) Render(w, h int) []string {
	if d.effortOf != nil {
		return d.renderEffort(w, h)
	}
	var head []string
	if d.err != "" {
		head = append(head, fit("  ! Could not load models: "+d.err+" (ctrl+r retry)", w))
	}
	if d.loading && len(d.models) == 0 {
		head = append(head, fit("  Loading models…", w))
	}
	d.extra = len(head)
	body := append(head, d.list.lines(w, h-2-len(head))...)
	return frame("Select model", body, "enter select  ctrl+f favorite  ctrl+e effort  ctrl+o providers  esc cancel", w, h)
}

func (d *ModelDialog) renderEffort(w, h int) []string {
	m := d.effortOf
	name := m.Name
	if name == "" {
		name = m.ModelID
	}
	var body []string
	if len(m.Efforts) == 0 {
		body = append(body, fit("  This model has no effort setting.", w))
	}
	isCur := d.cur == wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
	for i, l := range m.Efforts {
		line := layoutRow(listRow{Title: l, Mark: isCur && l == d.effort}, w)
		if i == d.effortCursor {
			line = selected(line, w)
		} else {
			line = fit(line, w)
		}
		body = append(body, line)
	}
	return frame("Effort: "+name, body, "enter select  esc back", w, h)
}
