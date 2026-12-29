package pages

import (
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// bomTabs are the tabs of the BOM page, in the Web_App order (Requirement
// 21.130). The id is the load section: SBOM has the page's own section.
var bomTabs = []struct{ id, label string }{
	{"", "SBOM"},
	{app.SecAIBOM, "AI-BOM"},
	{app.SecCloudBOM, "Cloud-BOM"},
}

// BOMComponent is one component of the active tab, in the shape the three
// BOMs share.
type BOMComponent struct {
	Group     string // the heading it is listed under
	Type      string
	Name      string
	Version   string
	Ecosystem string
	Licenses  []string
	Locations []string
	Findings  []api.BOMFinding
	Purl      string
	// Properties are the scanner properties, such as the relationship.
	Properties map[string]string
}

// Row is the text of the list row.
func (c BOMComponent) Row() string {
	txt := c.Name
	if c.Version != "" {
		txt += " " + c.Version
	}
	if c.Ecosystem != "" {
		txt += "  " + c.Ecosystem
	}
	if len(c.Licenses) > 0 {
		txt += "  " + strings.Join(c.Licenses, ", ")
	}
	return txt
}

// FilterBOM returns the components whose name, type, version or ecosystem
// contain the text, ignoring case; an empty text keeps all (Requirement
// 21.130).
func FilterBOM(list []BOMComponent, text string) []BOMComponent {
	q := strings.ToLower(strings.TrimSpace(text))
	if q == "" {
		return list
	}
	var out []BOMComponent
	for _, c := range list {
		if strings.Contains(strings.ToLower(c.Name+" "+c.Type+" "+c.Version+" "+c.Ecosystem), q) {
			out = append(out, c)
		}
	}
	return out
}

// bomFindingsFor returns the findings of a document that name the component.
func bomFindingsFor(all []api.BOMFinding, name, version string) []api.BOMFinding {
	var out []api.BOMFinding
	for _, f := range all {
		if f.Component == name && (f.Version == "" || version == "" || f.Version == version) {
			out = append(out, f)
		}
	}
	return out
}

func docComponents(d api.BOMDocument) []BOMComponent {
	out := make([]BOMComponent, 0, len(d.Components))
	for _, c := range d.Components {
		g := c.Type
		if g == "" {
			g = "component"
		}
		out = append(out, BOMComponent{Group: g, Type: c.Type, Name: c.Name, Version: c.Version, Licenses: c.Licenses,
			Locations: c.Locations, Findings: bomFindingsFor(d.Findings, c.Name, c.Version), Properties: c.Properties})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

func sbomComponents(assets []app.BOMAsset) []BOMComponent {
	var out []BOMComponent
	for _, a := range assets {
		g := a.Asset.AssetID + "  " + strconv.Itoa(a.Asset.PackageCount) + " packages"
		for _, p := range a.Packages {
			t := p.Type
			if t == "" {
				t = "library"
			}
			out = append(out, BOMComponent{Group: g, Type: t, Name: p.Name, Version: p.Version, Ecosystem: p.Ecosystem,
				Licenses: p.Licenses, Locations: p.Locations, Purl: p.Purl, Properties: p.Properties})
		}
		if len(a.Packages) == 0 {
			out = append(out, BOMComponent{Group: g})
		}
	}
	return out
}

// bomTabState is the load state and data of one tab.
type bomTabState struct {
	sec      section
	comps    []BOMComponent
	gaps     []api.BOMGap
	disabled bool // the Core answered 404 for this tab
}

// BOM is the Security BOM page with the tabs SBOM, AI-BOM and Cloud-BOM.
type BOM struct {
	base
	sec    section // the SBOM tab (the section loaded when the page opens)
	assets []app.BOMAsset
	tab    int
	tabs   [3]bomTabState
	search string
	csel   int // selected component of the active tab, among the shown ones
	init_  bool
	// Layout of the last wide render: first list row, screen row of the list,
	// list width, and the component of each list row (-1 for a heading).
	top, listY, listW int
	rowComp           []int
	tabX              [][2]int // cells of each tab in the tab row
	wide              bool
}

var (
	_ app.View        = (*BOM)(nil)
	_ app.MessageView = (*BOM)(nil)
)

func (v *BOM) setup() {
	if !v.init_ {
		v.init_ = true
		for i, t := range bomTabs {
			v.tabs[i].sec.name = "Security BOM " + t.label
		}
		v.tabs[0].sec.name = "Security BOM"
	}
}

// Tab returns the label of the active tab.
func (v *BOM) Tab() string { return bomTabs[v.tab].label }

func (v *BOM) shown() []BOMComponent {
	v.setup()
	return FilterBOM(v.tabs[v.tab].comps, v.search)
}

// layout builds the rows: a heading per group, the components, and the detail
// rows under the selected component. It returns the row of the selection.
func (v *BOM) layout() (rows []line, selRow int) {
	list := v.shown()
	if v.csel >= len(list) {
		v.csel = len(list) - 1
	}
	if v.csel < 0 {
		v.csel = 0
	}
	group := ""
	started := false
	for i, c := range list {
		if !started || c.Group != group {
			group, started = c.Group, true
			rows = append(rows, line{Text: c.Group, Head: true})
		}
		if c.Name == "" {
			continue
		}
		if i == v.csel {
			selRow = len(rows)
		}
		rows = append(rows, line{Text: c.Row()})
		if i == v.csel {
			rows = append(rows, v.detail(c)...)
		}
	}
	return rows, selRow
}

func (v *BOM) detail(c BOMComponent) []line {
	d := func(s string) line { return line{Text: "    " + s, Head: true} }
	out := []line{d("type: " + orDash(c.Type) + "  version: " + orDash(c.Version) + "  licenses: " + orDash(strings.Join(c.Licenses, ", ")))}
	out = append(out, d("locations: "+orDash(strings.Join(c.Locations, ", "))))
	if len(c.Findings) == 0 {
		return append(out, d("findings: none"))
	}
	for _, f := range c.Findings {
		out = append(out, line{Text: "    " + strings.ToUpper(f.Severity) + "  " + f.Rule + "  " + f.Message, Tok: SeverityToken(f.Severity), Head: true})
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Render implements app.View.
func (v *BOM) Render(env app.Env, w, h int) []string {
	v.setup()
	v.wide = false
	var tabs []string
	for i, t := range bomTabs {
		if i == v.tab {
			tabs = append(tabs, "["+t.label+"]")
		} else {
			tabs = append(tabs, " "+t.label+" ")
		}
	}
	head := []string{strings.Join(tabs, " ")}
	if v.search != "" {
		head = append(head, "search: "+v.search)
	}
	ts := &v.tabs[v.tab]
	for _, g := range ts.gaps {
		head = append(head, paint(env, v.opts.NoColor, tokWeak, "incomplete: "+g.Provider+" ("+g.Cause+")"))
	}
	rows, selRow := v.layout()
	v.sel = selRow
	var st []string
	switch {
	case ts.disabled:
		st = []string{bomTabs[v.tab].label + " is not enabled"}
	default:
		st = ts.sec.lines("r")
		if ts.sec.loaded && len(st) == 0 && len(v.shown()) == 0 {
			st = []string{EmptyBOM}
		}
	}
	if w >= findingsPaneMin && len(v.shown()) > 0 {
		return v.renderWide(env, w, h, st, ts.gaps)
	}
	return v.frame(env, w, h, head, rows, st, "left/right tab  / search  r reload  esc back")
}

func (v *BOM) move(d int) {
	n := len(v.shown())
	v.csel += d
	if v.csel >= n {
		v.csel = n - 1
	}
	if v.csel < 0 {
		v.csel = 0
	}
}

// switchTab shows another tab and loads it when it is shown for the first time
// (Requirement 21.130).
func (v *BOM) switchTab(d int) app.Outcome {
	v.setup()
	n := len(bomTabs)
	v.tab = (v.tab + d + n) % n
	v.csel = 0
	ts := &v.tabs[v.tab]
	if v.tab == 0 || ts.sec.loaded || ts.sec.pending || ts.disabled || ts.sec.err != "" {
		return app.Outcome{}
	}
	ts.sec.retry()
	return reload(app.PageBOM, bomTabs[v.tab].id)
}

// Action implements app.View.
func (v *BOM) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.setup()
		v.move(d)
		return app.Outcome{}, true
	}
	return app.Outcome{}, false
}

// Key implements app.View.
func (v *BOM) Key(env app.Env, k dialogs.Key) app.Outcome {
	v.setup()
	switch {
	case isEsc(k):
		return app.Outcome{Msgs: []any{home()}}
	case k.Is("left"):
		return v.switchTab(-1)
	case k.Is("right"):
		return v.switchTab(1)
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch strings.ToLower(t) {
	case copyKey:
		if out, ok := copyDiagnostics(env, &v.tabs[v.tab].sec); ok {
			return out
		}
	case "r":
		ts := &v.tabs[v.tab]
		ts.disabled = false
		if ts.sec.retry() {
			return reload(app.PageBOM, bomTabs[v.tab].id)
		}
	case "/":
		return app.Outcome{Msgs: []any{openInput(app.PageBOM, "search", "Search components (empty clears)", v.search)}}
	case "j":
		v.move(1)
	case "k":
		v.move(-1)
	}
	return app.Outcome{}
}

// Message implements app.MessageView.
func (v *BOM) Message(_ app.Env, msg any) app.Outcome {
	v.setup()
	tabOf := func(section string) *bomTabState {
		for i, t := range bomTabs {
			if t.id == section {
				return &v.tabs[i]
			}
		}
		return nil
	}
	switch m := msg.(type) {
	case app.PageLoaded:
		if m.Page != app.PageBOM {
			break
		}
		switch d := m.Data.(type) {
		case []app.BOMAsset:
			v.assets = d
			v.tabs[0].comps = sbomComponents(d)
			v.tabs[0].sec.done()
			v.tabs[0].sec.name = "Security BOM"
		case api.BOMDocument:
			if ts := tabOf(m.Section); ts != nil {
				ts.comps, ts.gaps, ts.disabled = docComponents(d), d.Incomplete, false
				name := ts.sec.name
				ts.sec.done()
				ts.sec.name = name
			}
		}
	case app.PageFailed:
		if m.Page != app.PageBOM {
			break
		}
		if ts := tabOf(m.Section); ts != nil {
			if m.Unavailable && m.Section != "" {
				ts.sec.pending, ts.disabled = false, true // this tab is not enabled; the others stay usable
				break
			}
			ts.sec.fail(m)
		}
	case input:
		if m.Page == app.PageBOM && m.Key == "search" {
			v.search, v.csel = m.Value, 0
		}
	}
	return app.Outcome{}
}
