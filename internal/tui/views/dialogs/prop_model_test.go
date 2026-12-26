package dialogs

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var effortPool = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// modelWorld is a generated catalog with favorites, a recent list and the
// current selection.
type modelWorld struct {
	st store.State
}

func drawModelWorld(t *rapid.T) modelWorld {
	name := rapid.StringMatching(`[A-Z][A-Z0-9]{0,6}`)
	nProv := rapid.IntRange(1, 4).Draw(t, "providers")
	st := store.NewState()
	for i := 0; i < nProv; i++ {
		st.Models.Providers = append(st.Models.Providers, wire.ProviderEntry{ID: fmt.Sprintf("p%d", i), Name: name.Draw(t, "provider name")})
	}
	var refs []wire.ModelRef
	for i := 0; i < nProv; i++ {
		n := rapid.IntRange(0, 6).Draw(t, "models of provider")
		for j := 0; j < n; j++ {
			id := fmt.Sprintf("p%dm%d", i, j)
			levels := rapid.SliceOfNDistinct(rapid.SampledFrom(effortPool), 0, len(effortPool), func(s string) string { return s }).Draw(t, "efforts")
			st.Models.Models = append(st.Models.Models, wire.ModelEntry{
				ProviderID: fmt.Sprintf("p%d", i), ModelID: id, Name: name.Draw(t, "model name") + " " + strings.ToUpper(id), Efforts: levels,
			})
			refs = append(refs, wire.ModelRef{ProviderID: fmt.Sprintf("p%d", i), ModelID: id})
		}
	}
	if len(refs) > 0 {
		for _, r := range refs {
			if rapid.Bool().Draw(t, "favorite") {
				st.Favorites[r] = true
			}
		}
		st.Recent = rapid.SliceOfN(rapid.SampledFrom(refs), 0, 12).Draw(t, "recent")
		if rapid.Bool().Draw(t, "has selection") {
			st.Selection.Model = rapid.SampledFrom(refs).Draw(t, "selected")
		}
	}
	return modelWorld{st: st}
}

func (w modelWorld) providerName(id string) string {
	for _, p := range w.st.Models.Providers {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

// expected is the row list the requirements describe: Favorites first, Recent
// (at most 5, no favorite) second, then the other models by provider.
func (w modelWorld) expected() []string {
	var rows []string
	shown := map[wire.ModelRef]bool{}
	ref := func(m wire.ModelEntry) wire.ModelRef {
		return wire.ModelRef{ProviderID: m.ProviderID, ModelID: m.ModelID}
	}
	for _, m := range w.st.Models.Models {
		if w.st.Favorites[ref(m)] {
			rows = append(rows, GroupFavorites+"\t"+m.ProviderID+"/"+m.ModelID)
			shown[ref(m)] = true
		}
	}
	n := 0
	for _, r := range w.st.Recent {
		if n == store.MaxRecentModels || shown[r] {
			continue
		}
		rows = append(rows, GroupRecent+"\t"+r.ProviderID+"/"+r.ModelID)
		shown[r] = true
		n++
	}
	for _, p := range w.st.Models.Providers {
		for _, m := range w.st.Models.Models {
			if m.ProviderID == p.ID && !shown[ref(m)] {
				rows = append(rows, p.Name+"\t"+m.ProviderID+"/"+m.ModelID)
			}
		}
	}
	return rows
}

func (w modelWorld) entry(id string) wire.ModelEntry {
	for _, m := range w.st.Models.Models {
		if m.ProviderID+"/"+m.ModelID == id {
			return m
		}
	}
	return wire.ModelEntry{}
}

// Feature: bellu-code-tui, Property 21: Model dialog grouping, filtering and effort listing
//
// **Validates: Requirements 6.3, 6.4, 6.5, 6.9, 6.10**
func TestProp21ModelDialogGroupingFilteringAndEfforts(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		w := drawModelWorld(rt)
		all := w.expected()

		// 6.3: groups and their order.
		d := NewModelDialog(w.st)
		if got := d.Visible(); strings.Join(got, "|") != strings.Join(all, "|") {
			rt.Fatalf("unfiltered rows\n got %q\nwant %q", got, all)
		}

		// 6.4, 6.5: a case-insensitive match on provider or model name.
		var filter string
		if len(w.st.Models.Models) > 0 && rapid.Bool().Draw(rt, "filter from a name") {
			m := rapid.SampledFrom(w.st.Models.Models).Draw(rt, "named model")
			src := []rune(m.Name)
			if rapid.Bool().Draw(rt, "provider name") {
				src = []rune(w.providerName(m.ProviderID))
			}
			from := rapid.IntRange(0, len(src)-1).Draw(rt, "from")
			to := rapid.IntRange(from+1, len(src)).Draw(rt, "to")
			filter = string(src[from:to])
			if rapid.Bool().Draw(rt, "lower case") {
				filter = strings.ToLower(filter)
			}
		} else {
			filter = rapid.StringMatching(`[a-z0-9]{1,4}`).Draw(rt, "free filter")
		}
		var want []string
		for _, row := range all {
			id := strings.SplitN(row, "\t", 2)[1]
			m := w.entry(id)
			if strings.Contains(strings.ToLower(w.providerName(m.ProviderID)), strings.ToLower(filter)) ||
				strings.Contains(strings.ToLower(m.Name), strings.ToLower(filter)) {
				want = append(want, row)
			}
		}
		d = NewModelDialog(w.st)
		typeInto(d, filter)
		if got := d.Visible(); strings.Join(got, "|") != strings.Join(want, "|") {
			rt.Fatalf("filter %q\n got %q\nwant %q", filter, got, want)
		}
		if d.Filter() != filter {
			rt.Fatalf("filter text %q was not kept (%q)", filter, d.Filter())
		}
		if len(want) == 0 {
			if out := strings.Join(d.Render(60, 12), "\n"); !strings.Contains(out, "No models match") {
				rt.Fatalf("no empty-result message:\n%s", out)
			}
		}

		// 6.9, 6.10: the effort control lists the levels of the model in the
		// Core's order, marks the current one, and says so when there are none.
		d = NewModelDialog(w.st)
		rows := d.Visible()
		if len(rows) == 0 {
			return
		}
		m := w.entry(strings.SplitN(rows[0], "\t", 2)[1])
		d.Key(k("ctrl+e"))
		out := d.Render(60, 20)
		var tokens []string
		for _, line := range out[1:] {
			tokens = append(tokens, strings.Fields(line)...)
		}
		var listed []string
		for _, tok := range tokens {
			for _, l := range effortPool {
				if tok == l {
					listed = append(listed, tok)
				}
			}
		}
		if strings.Join(listed, ",") != strings.Join(m.Efforts, ",") {
			rt.Fatalf("effort levels of %s: listed %v, model has %v", m.ModelID, listed, m.Efforts)
		}
		if len(m.Efforts) == 0 && !strings.Contains(strings.Join(out, "\n"), "no effort setting") {
			rt.Fatalf("no notice for a model without efforts:\n%s", strings.Join(out, "\n"))
		}
		if len(m.Efforts) > 0 && strings.Contains(strings.Join(out, "\n"), "no effort setting") {
			rt.Fatal("notice shown for a model with efforts")
		}
	})
}
