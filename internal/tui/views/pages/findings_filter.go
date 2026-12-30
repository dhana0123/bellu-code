package pages

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// FindingFilters are the filters of the findings page (Requirement 21.126).
// Severity, Status, Type, Category, Source and Project are sent to the Core as
// query parameters; Search, Purl, Ecosystem and File narrow the loaded rows,
// as the Web_App does. An empty value means no filter.
type FindingFilters struct {
	Search, Severity, Status, Type, Category, Source, Project string
	Purl, Ecosystem, File                                     string
	// Sort is a Core sort such as `-last_seen`; empty means the default.
	Sort string
}

// DefaultFindingSort is the sort the page asks for unless it is changed.
const DefaultFindingSort = "-last_seen"

// FindingSorts are the sorts of the Web_App findings page.
var FindingSorts = []string{"-last_seen", "last_seen", "-first_seen", "first_seen", "-severity", "severity", "-risk_score", "risk_score"}

// Active reports whether any filter is set.
func (f FindingFilters) Active() bool {
	g := f
	g.Sort = ""
	return g != FindingFilters{}
}

// loadArgs returns the effect arguments of a load with these filters.
func (f FindingFilters) loadArgs(cursor string) []string {
	var kv []string
	add := func(k, v string) {
		if v != "" {
			kv = append(kv, k, v)
		}
	}
	add("severity", f.Severity)
	add("status", f.Status)
	add("type", f.Type)
	add("category", f.Category)
	add("source", f.Source)
	add("asset", f.Project)
	add("sort", f.Sort)
	add("cursor", cursor)
	return kv
}

var ecosystemRE = regexp.MustCompile(`(?i)^pkg:([a-z0-9.+-]+)/`)

// findingEcosystem is the type of the first package URL of a finding
// (`pkg:npm/x` gives `npm`), or "".
func findingEcosystem(f api.Finding) string {
	for _, e := range f.Evidence {
		if e.Kind != "package" {
			continue
		}
		if m := ecosystemRE.FindStringSubmatch(e.Ref); m != nil {
			return strings.ToLower(m[1])
		}
	}
	return ""
}

// Matches reports whether a finding satisfies every set filter.
func (f FindingFilters) Matches(x api.Finding) bool {
	eq := func(want, got string) bool { return want == "" || strings.EqualFold(want, got) }
	if !eq(f.Severity, x.Severity) || !eq(f.Status, x.Status) || !eq(f.Type, x.Type) ||
		!eq(f.Category, x.Category) || !eq(f.Source, x.Source) || !eq(f.Project, x.AssetID) {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Search)); q != "" &&
		!strings.Contains(strings.ToLower(x.Title+" "+x.RuleID+" "+x.AssetID+" "+x.Source), q) {
		return false
	}
	if f.Purl != "" && !hasEvidence(x, func(e api.Evidence) bool { return e.Kind == "package" && e.Ref == f.Purl }) {
		return false
	}
	if f.Ecosystem != "" && findingEcosystem(x) != strings.ToLower(f.Ecosystem) {
		return false
	}
	if f.File != "" {
		file := strings.ToLower(f.File)
		if !hasEvidence(x, func(e api.Evidence) bool { return e.Kind == "file" && strings.Contains(strings.ToLower(e.Ref), file) }) {
			return false
		}
	}
	return true
}

func hasEvidence(x api.Finding, ok func(api.Evidence) bool) bool {
	for _, e := range x.Evidence {
		if ok(e) {
			return true
		}
	}
	return false
}

// FilterFindings returns the rows that satisfy every filter, in their order.
func FilterFindings(rows []api.Finding, f FindingFilters) []api.Finding {
	out := make([]api.Finding, 0, len(rows))
	for _, r := range rows {
		if f.Matches(r) {
			out = append(out, r)
		}
	}
	return out
}

// GroupBy is how the findings page groups rows (Requirement 21.128).
type GroupBy string

// The groupings; the default is GroupStatus, as in the Web_App.
const (
	GroupStatus   GroupBy = "status"
	GroupSeverity GroupBy = "severity"
	GroupNone     GroupBy = "none"
)

// StatusOrder is the order of the status groups: active work first.
var StatusOrder = []string{"in_progress", "open", "accepted_risk", "ignored", "completed", "resolved"}

// StatusLabel is the label of a finding status.
func StatusLabel(s string) string {
	switch s {
	case "open":
		return "Open"
	case "in_progress":
		return "In progress"
	case "resolved":
		return "Resolved"
	case "ignored":
		return "Ignored"
	case "accepted_risk":
		return "Accepted risk"
	case "completed":
		return "Completed"
	}
	return s
}

// FindingGroup is one heading of the grouped list with its rows.
type FindingGroup struct {
	Key, Label string
	Rows       []api.Finding
}

// GroupFindings splits rows into groups and keeps the row order inside each
// group. Empty groups are left out and a status or severity the page does not
// know goes to a trailing `Other` group. GroupNone gives one group with every
// row (Requirement 21.128).
func GroupFindings(rows []api.Finding, by GroupBy) []FindingGroup {
	if by == GroupNone {
		if len(rows) == 0 {
			return nil
		}
		return []FindingGroup{{Key: "all", Label: "All findings", Rows: append([]api.Finding(nil), rows...)}}
	}
	order := severities
	keyOf := func(f api.Finding) string { return strings.ToLower(f.Severity) }
	label := func(k string) string { return strings.ToUpper(k[:1]) + k[1:] }
	if by == GroupStatus {
		order, keyOf, label = StatusOrder, func(f api.Finding) string { return f.Status }, StatusLabel
	}
	buckets := map[string][]api.Finding{}
	var other []api.Finding
	known := map[string]bool{}
	for _, k := range order {
		known[k] = true
	}
	for _, r := range rows {
		if k := keyOf(r); known[k] {
			buckets[k] = append(buckets[k], r)
		} else {
			other = append(other, r)
		}
	}
	var out []FindingGroup
	for _, k := range order {
		if len(buckets[k]) > 0 {
			out = append(out, FindingGroup{Key: k, Label: label(k), Rows: buckets[k]})
		}
	}
	if len(other) > 0 {
		out = append(out, FindingGroup{Key: "other", Label: "Other", Rows: other})
	}
	return out
}

// ---- the page ----

// Findings is the Security Findings page: filters, grouping, paging and the
// status change (Requirements 10.9 and 21.125 to 21.129).
type Findings struct {
	base
	sec     section
	items   []api.Finding
	cursor  string // Core cursor of the next page, "" when there is none
	filters FindingFilters
	group   GroupBy
	open    map[string]bool
	init_   bool
	gen     int // changes with every load that replaces the rows
	more    bool
	refs    []findingRef
	status  map[string]bool // finding ids with a status change in flight
	// Layout of the last render: the detail pane is shown (wide), the first
	// list row shown (top), the screen row of the list (listY) and its width.
	wide         bool
	top          int
	listY, listW int
	btns         []paneBtn // action buttons of the detail pane
}

// findingRef says what a list row stands for.
type findingRef struct {
	kind refKind
	id   string
}

type refKind int

const (
	refHead refKind = iota
	refFinding
	refDetail
	refMore
)

var (
	_ app.View        = (*Findings)(nil)
	_ app.MessageView = (*Findings)(nil)
)

func (v *Findings) setup() {
	if !v.init_ {
		v.init_, v.open, v.status = true, map[string]bool{}, map[string]bool{}
		v.group = GroupStatus
		v.sec.name = "Security Findings"
	}
}

// Filters returns the filters that are set.
func (v *Findings) Filters() FindingFilters { v.setup(); return v.filters }

// Grouping returns the grouping.
func (v *Findings) Grouping() GroupBy { v.setup(); return v.group }

func (v *Findings) shown() []api.Finding { v.setup(); return FilterFindings(v.items, v.filters) }

// layout builds the list rows and what each stands for.
func (v *Findings) layout() ([]line, []findingRef) {
	var out []line
	var refs []findingRef
	for _, g := range GroupFindings(v.shown(), v.group) {
		if v.group != GroupNone {
			out = append(out, line{Text: g.Label + " " + strconv.Itoa(len(g.Rows)), Head: true})
			refs = append(refs, findingRef{kind: refHead})
		}
		for _, f := range g.Rows {
			out = append(out, line{Text: f.Title, Tok: SeverityToken(f.Severity)})
			refs = append(refs, findingRef{kind: refFinding, id: f.ID})
			// The inline detail row is for terminals too narrow for the pane.
			if v.open[f.ID] && !v.wide {
				out = append(out, line{Text: f.Description + " (" + strconv.Itoa(f.Occurrences) + " occurrences, rule " + f.RuleID + ")", Head: true})
				refs = append(refs, findingRef{kind: refDetail, id: f.ID})
			}
		}
	}
	if v.cursor != "" {
		txt := "Load more"
		if v.more {
			txt = "Loading more..."
		}
		out = append(out, line{Text: txt, Tok: tokWeak})
		refs = append(refs, findingRef{kind: refMore})
	}
	return out, refs
}

func (v *Findings) rows() []line { l, r := v.layout(); v.refs = r; return l }

func (v *Findings) refAt(i int) findingRef {
	v.rows()
	if i < 0 || i >= len(v.refs) {
		return findingRef{kind: refHead}
	}
	return v.refs[i]
}

// selectedID is the finding under the selection, "" when there is none.
func (v *Findings) selectedID() string {
	if r := v.refAt(v.sel); r.kind == refFinding || r.kind == refDetail {
		return r.id
	}
	return ""
}

func (v *Findings) filterHead() string {
	f := v.filters
	sev, st := orAll(f.Severity), orAll(f.Status)
	sort := f.Sort
	if sort == "" {
		sort = DefaultFindingSort
	}
	parts := []string{"severity: " + sev, "status: " + st, "group: " + string(v.group), "sort: " + sort}
	for _, p := range []struct{ k, v string }{{"type", f.Type}, {"category", f.Category}, {"source", f.Source}, {"project", f.Project},
		{"search", f.Search}, {"package", f.Purl}, {"ecosystem", f.Ecosystem}, {"file", f.File}} {
		if p.v != "" {
			parts = append(parts, p.k+": "+p.v)
		}
	}
	return strings.Join(parts, "  ")
}

func orAll(s string) string {
	if s == "" {
		return "all"
	}
	return s
}

// Render implements app.View.
func (v *Findings) Render(env app.Env, w, h int) []string {
	v.setup()
	v.wide = w >= findingsPaneMin && len(v.shown()) > 0
	rows := v.rows()
	st := v.sec.lines("r")
	if v.sec.loaded && len(st) == 0 && len(rows) == 0 {
		st = []string{EmptyFindings}
		if v.filters.Active() && len(v.items) > 0 {
			st = []string{"No findings match the filters. Press c to clear them."}
		}
	}
	v.clampSel(len(rows))
	if len(rows) > 0 && rows[v.sel].Head && v.refAt(v.sel).kind == refHead {
		v.sel = selectable(rows, v.sel, 1)
	}
	hint := "↑↓ select  enter details  x fix  i ignore  o close  d complete  t status  f filter  / search  g group  s severity  c clear  r reload  esc back"
	if v.wide {
		hint = "↑↓ select  x fix  i ignore  o close  d complete  t status  f filter  / search  g group  s severity  c clear  r reload  esc back"
	}
	return v.renderPage(env, w, h, rows, st, hint)
}

// reloadArgs returns the args of a load of the first page.
func (v *Findings) reload() app.Outcome {
	v.gen++
	v.cursor, v.more = "", false
	v.sec.retry()
	return reload(app.PageFindings, "", append(v.filters.loadArgs(""), "gen", strconv.Itoa(v.gen))...)
}

// loadMore asks for the next page, with the filters of the pages shown.
func (v *Findings) loadMore() app.Outcome {
	if v.cursor == "" || v.more {
		return app.Outcome{}
	}
	v.more = true
	return reload(app.PageFindings, app.SecMore, append(v.filters.loadArgs(v.cursor), "gen", strconv.Itoa(v.gen))...)
}

// setFilters applies new filters: the Core filters reload the list, the
// others only narrow the rows.
func (v *Findings) setFilters(nf FindingFilters) app.Outcome {
	old := v.filters
	v.filters = nf
	v.sel = 0
	a, b := old, nf
	a.Search, a.Purl, a.Ecosystem, a.File = "", "", "", ""
	b.Search, b.Purl, b.Ecosystem, b.File = "", "", "", ""
	if a == b {
		return app.Outcome{}
	}
	return v.reload()
}

// Action implements app.View.
func (v *Findings) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.step(v.rows(), d)
		return app.Outcome{}, true
	}
	if a == keys.ActSubmit {
		v.setup()
		switch r := v.refAt(v.sel); r.kind {
		case refFinding:
			v.open[r.id] = !v.open[r.id]
		case refMore:
			return v.loadMore(), true
		}
		return app.Outcome{}, true
	}
	return app.Outcome{}, false
}

// Key implements app.View.
func (v *Findings) Key(env app.Env, k dialogs.Key) app.Outcome {
	v.setup()
	if isEsc(k) {
		return app.Outcome{Msgs: []any{home()}}
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch strings.ToLower(t) {
	case copyKey:
		if out, ok := copyDiagnostics(env, &v.sec); ok {
			return out
		}
	case "r":
		return v.reload()
	case "s":
		nf := v.filters
		nf.Severity = nextOf(severities, nf.Severity)
		return v.setFilters(nf)
	case "f":
		return app.Outcome{Msgs: []any{v.filterMenu()}}
	case "/":
		return app.Outcome{Msgs: []any{openInput(app.PageFindings, "search", "Search findings", v.filters.Search)}}
	case "c":
		keep := v.filters.Sort
		return v.setFilters(FindingFilters{Sort: keep})
	case "g":
		v.group = map[GroupBy]GroupBy{GroupStatus: GroupSeverity, GroupSeverity: GroupNone, GroupNone: GroupStatus}[v.group]
		v.sel = 0
	case "t":
		return v.statusMenu(env)
	case keyFix, keyIgnore, keyClose, keyComplete:
		return v.runAct(env, strings.ToLower(t))
	case "m":
		return v.loadMore()
	case "j":
		v.step(v.rows(), 1)
	case "k":
		v.step(v.rows(), -1)
	}
	return app.Outcome{}
}

// nextOf returns the value after cur in list, "" (no filter) after the last.
func nextOf(list []string, cur string) string {
	if cur == "" {
		return list[0]
	}
	for i, x := range list {
		if strings.EqualFold(x, cur) {
			if i+1 < len(list) {
				return list[i+1]
			}
			return ""
		}
	}
	return ""
}

// filterMenu lists the filters; choosing one asks for its value.
func (v *Findings) filterMenu() store.DialogOpened {
	items := []dialogs.Item{
		{ID: "severity", Title: "Severity"}, {ID: "status", Title: "Status"}, {ID: "type", Title: "Type"},
		{ID: "category", Title: "Category"}, {ID: "source", Title: "Source"}, {ID: "project", Title: "Project"},
		{ID: "purl", Title: "Package URL"}, {ID: "ecosystem", Title: "Ecosystem"}, {ID: "file", Title: "File"},
		{ID: "search", Title: "Search text"}, {ID: "sort", Title: "Sort"},
	}
	return openChoose(app.PageFindings, "menu", "Filter findings", items)
}

// onChosen handles a value picked in a findings dialog.
func (v *Findings) onChosen(env app.Env, c chosen) app.Outcome {
	f := v.filters
	switch c.Key {
	case "menu":
		switch c.Value {
		case "severity":
			return app.Outcome{Msgs: []any{openChoose(app.PageFindings, "severity", "Severity", withAny(strs(severities)))}}
		case "status":
			return app.Outcome{Msgs: []any{openChoose(app.PageFindings, "status", "Status", withAny(statusItems()))}}
		case "sort":
			return app.Outcome{Msgs: []any{openChoose(app.PageFindings, "sort", "Sort", strs(FindingSorts))}}
		default:
			cur := map[string]string{"type": f.Type, "category": f.Category, "source": f.Source, "project": f.Project,
				"purl": f.Purl, "ecosystem": f.Ecosystem, "file": f.File, "search": f.Search}[c.Value]
			return app.Outcome{Msgs: []any{openInput(app.PageFindings, c.Value, "Filter by "+c.Value+" (empty clears)", cur)}}
		}
	case "severity":
		f.Severity = anyToEmpty(c.Value)
	case "status":
		f.Status = anyToEmpty(c.Value)
	case "sort":
		f.Sort = c.Value
	case "status-set":
		if needsReason(c.Value) {
			return app.Outcome{Msgs: []any{openInput(app.PageFindings, "reason:"+c.Value, reasonTitle(c.Value), "", c.Extra)}}
		}
		return v.changeStatus(env, c.Extra, c.Value)
	}
	return v.setFilters(f)
}

func anyToEmpty(s string) string {
	if s == "any" {
		return ""
	}
	return s
}

func withAny(items []dialogs.Item) []dialogs.Item {
	return append([]dialogs.Item{{ID: "any", Title: "Any"}}, items...)
}

func strs(l []string) []dialogs.Item {
	out := make([]dialogs.Item, len(l))
	for i, s := range l {
		out[i] = dialogs.Item{ID: s, Title: s}
	}
	return out
}

func statusItems() []dialogs.Item {
	out := make([]dialogs.Item, len(api.FindingStatuses))
	for i, s := range api.FindingStatuses {
		out[i] = dialogs.Item{ID: s, Title: StatusLabel(s)}
	}
	return out
}

// onInput handles a text typed in a findings dialog.
func (v *Findings) onInput(in input) app.Outcome {
	f := v.filters
	val := strings.TrimSpace(in.Value)
	switch in.Key {
	case "search":
		f.Search = val
	case "type":
		f.Type = val
	case "category":
		f.Category = val
	case "source":
		f.Source = val
	case "project":
		f.Project = val
	case "purl":
		f.Purl = val
	case "ecosystem":
		f.Ecosystem = val
	case "file":
		f.File = val
	}
	return v.setFilters(f)
}

// Message implements app.MessageView.
func (v *Findings) Message(env app.Env, msg any) app.Outcome {
	v.setup()
	switch m := msg.(type) {
	case app.PageLoaded:
		if m.Page != app.PageFindings {
			break
		}
		switch d := m.Data.(type) {
		case api.FindingsPage: // loaded without the extension: one page
			v.items, v.cursor, v.more = d.Items, d.NextCursor, false
		case FindingsLoaded:
			v.applyLoaded(m.Section, d)
		default:
			return app.Outcome{}
		}
		v.sec.done()
		v.sec.name = "Security Findings"
		v.clampSel(len(v.rows()))
	case app.PageFailed:
		if m.Page == app.PageFindings {
			v.more = false
			v.sec.fail(m)
		}
	case app.PageActionResult:
		if m.Page == app.PageFindings && m.Op == app.OpFindingStatus {
			return v.statusResult(env, m)
		}
	case chosen:
		if m.Page == app.PageFindings {
			return v.onChosen(env, m)
		}
	case input:
		if m.Page == app.PageFindings {
			if status, ok := strings.CutPrefix(m.Key, "reason:"); ok {
				if m.Value == "" {
					v.setNote("A reason is needed to set "+StatusLabel(status)+".", true)
					return app.Outcome{}
				}
				return v.changeStatusReason(env, m.Extra, status, m.Value)
			}
			return v.onInput(m)
		}
	}
	return app.Outcome{}
}

// FindingsLoaded is the data of a findings load of the extension.
type FindingsLoaded = app.FindingsLoaded

// applyLoaded replaces the rows with a first page or appends a further page.
// A page of an older load (the filters changed since) is dropped.
func (v *Findings) applyLoaded(section string, d FindingsLoaded) {
	if d.Gen != strconv.Itoa(v.gen) && d.Gen != "" {
		return
	}
	if section == app.SecMore {
		keep := v.selectedID()
		wasMore := v.refAt(v.sel).kind == refMore
		v.items = MergePages(v.items, d.Page.Items)
		v.cursor, v.more = d.Page.NextCursor, false
		v.keepSelection(keep, wasMore, d.Page.Items)
		return
	}
	keep := v.selectedID()
	v.items, v.cursor, v.more = d.Page.Items, d.Page.NextCursor, false
	v.keepSelection(keep, false, nil)
}

// MergePages appends a further page to the rows loaded so far. A row the Core
// sends twice (the list moved between two requests) stays at its first place,
// so concatenating the pages gives the rows of one request (Requirement
// 21.127).
func MergePages(have, page []api.Finding) []api.Finding {
	seen := make(map[string]bool, len(have)+len(page))
	for _, f := range have {
		seen[f.ID] = true
	}
	out := append([]api.Finding(nil), have...)
	for _, f := range page {
		if !seen[f.ID] {
			seen[f.ID] = true
			out = append(out, f)
		}
	}
	return out
}

// keepSelection puts the selection back on the finding it was on. When the
// selection was on the Load more row it goes to the first appended finding.
func (v *Findings) keepSelection(id string, wasMore bool, added []api.Finding) {
	if wasMore && len(added) > 0 {
		id = added[0].ID
	}
	if id == "" {
		return
	}
	for i := range v.rows() {
		if v.refs[i].kind == refFinding && v.refs[i].id == id {
			v.sel = i
			return
		}
	}
}

// jsonOf is a small helper of the settings and customize files.
func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
