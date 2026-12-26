package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindSkills is the dialog kind of the skill picker (Requirement 21.65).
const KindSkills store.DialogKind = "skills"

// EffSkillsLoad asks the app to load the skills (no arguments). The result is
// SkillsLoaded.
const EffSkillsLoad store.EffectKind = "dlg21_skills_load"

// SkillRow is one skill of the picker.
type SkillRow struct {
	Name        string
	Description string
	Scope       string // where the skill comes from: project, user, plugin name
}

// SkillsLoaded is the result of EffSkillsLoad.
type SkillsLoaded struct {
	Msg
	Skills []SkillRow
	Err    string
}

// SkillChosen reports the skill picked in the dialog. SessionID is empty when
// no session is open; the app then inserts "/<name> " into the Home_View
// Composer instead of calling the Core (Requirement 21.66).
type SkillChosen struct {
	Name      string
	SessionID string
}

// InsertText is the text the Home_View Composer gets for a chosen skill.
func (c SkillChosen) InsertText() string { return "/" + c.Name + " " }

// SkillPicker lists the skills with name, description and scope, filtered as
// the user types.
type SkillPicker struct {
	emitter
	list    pickList
	sty     style
	session string
	loading bool
	err     string
}

// NewSkillPicker creates the picker for the session of the state (empty on
// the Home_View) and asks the app to load the skills.
func NewSkillPicker(st store.State, sessionID string) *SkillPicker {
	d := &SkillPicker{session: sessionID, sty: styleOf(st), loading: true}
	d.list.Empty = "No skills"
	d.effect(EffSkillsLoad)
	return d
}

// Update implements Updater.
func (d *SkillPicker) Update(msg any) Result {
	v, ok := msg.(SkillsLoaded)
	if !ok {
		return Result{}
	}
	d.loading, d.err = false, v.Err
	rows := make([]listRow, 0, len(v.Skills))
	for _, s := range v.Skills {
		title := s.Name
		if desc := firstLine(s.Description); desc != "" {
			title += "  " + d.sty.paint(tokWeak, desc)
		}
		rows = append(rows, listRow{ID: s.Name, Title: title, Hint: s.Scope,
			Fields: []string{s.Name, s.Description, s.Scope}})
	}
	d.list.setRows(rows)
	return Result{}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// IDs returns the names of the visible rows in display order.
func (d *SkillPicker) IDs() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

func (d *SkillPicker) choose(r listRow) Result {
	return Result{Done: true, Accepted: true, Value: SkillChosen{Name: r.ID, SessionID: d.session}}
}

// Key implements Dialog.
func (d *SkillPicker) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return d.choose(r)
		}
	case k.Is("ctrl+r"):
		d.loading, d.err = true, ""
		d.effect(EffSkillsLoad)
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *SkillPicker) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return d.choose(r)
	}
	return Result{}
}

// Render implements Dialog.
func (d *SkillPicker) Render(w, h int) []string {
	body := d.list.lines(w, h-2)
	switch {
	case d.loading:
		body = append(body[:1], append([]string{fit(d.sty.paint(tokWeak, "  Loading..."), w)}, body[1:]...)...)
	case d.err != "":
		body = append(body[:1], append([]string{fit(d.sty.errLine(d.err+" (ctrl+r retry)"), w)}, body[1:]...)...)
	}
	return frame("Skills", body, "enter activate  ctrl+r reload  esc cancel", w, h)
}

func init() {
	Register(KindSkills, func(env Env, d store.DialogState) *Entry {
		id := d.Args["session_id"]
		if id == "" && env.State.Route.Kind == store.RouteSession {
			id = env.State.Route.SessionID
		}
		return &Entry{Dialog: NewSkillPicker(env.State, id), Done: func(_ Env, r Result) Followup {
			if c, ok := r.Value.(SkillChosen); ok && r.Accepted {
				return Followup{Msgs: []any{c}}
			}
			return Followup{}
		}}
	})
}
