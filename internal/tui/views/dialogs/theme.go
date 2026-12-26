package dialogs

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// BelluThemeName is the name of the built-in theme.
const BelluThemeName = "bellu"

const (
	modePrefix  = "mode:"
	themePrefix = "theme:"
	// failedPrefix marks the row of a custom theme that failed to load.
	failedPrefix = "failed:"
)

// ThemeDialog lists the theme modes (light, dark, system) and the themes, the
// built-in one and the custom ones by name (Requirements 2.5 and 2.9). Moving the
// cursor previews the row at once; cancelling restores the theme in use. Choosing
// a row closes the dialog with a ThemePick; the app applies it and saves it to
// the Core configuration.
type ThemeDialog struct {
	emitter
	list       pickList
	origMode   string
	origName   string
	background string
	previewed  bool
	lastID     string
}

// NewThemeDialog creates the dialog. custom holds the names of the custom
// themes that loaded.
//
// The Terminal row selects the theme derived from the terminal palette
// (Requirement 21.102). Each custom theme that failed to load is listed after
// the themes that loaded, with its error, and cannot be chosen (Requirement
// 21.105).
func NewThemeDialog(st store.State, custom []string, failed ...theme.LoadFailure) *ThemeDialog {
	d := &ThemeDialog{origMode: st.Theme.Mode, origName: st.Theme.Name, background: st.Theme.Background}
	if d.origName == "" {
		d.origName = BelluThemeName
	}
	setting := st.Prefs.ThemeMode
	if setting == "" {
		setting = string(theme.SettingSystem)
	}
	active := st.Prefs.Theme
	if active == "" {
		active = BelluThemeName
	}
	rows := []listRow{
		{ID: modePrefix + "light", Title: "Light", Group: "Mode", Mark: setting == "light"},
		{ID: modePrefix + "dark", Title: "Dark", Group: "Mode", Mark: setting == "dark"},
		{ID: modePrefix + "system", Title: "System", Hint: "follows the terminal", Group: "Mode", Mark: setting == "system"},
		{ID: themePrefix + BelluThemeName, Title: "Bellu", Group: "Theme", Mark: active == BelluThemeName},
		{ID: themePrefix + theme.TerminalThemeName, Title: theme.TerminalThemeName, Hint: "terminal colors", Group: "Theme", Mark: strings.EqualFold(active, theme.TerminalThemeName)},
	}
	for _, n := range custom {
		if n == BelluThemeName {
			continue
		}
		rows = append(rows, listRow{ID: themePrefix + n, Title: n, Hint: "custom", Group: "Theme", Mark: active == n})
	}
	for _, f := range failed {
		rows = append(rows, listRow{ID: failedPrefix + f.Name, Title: f.Name, Hint: "failed: " + firstLine(f.Err), Group: "Theme", Disabled: true})
	}
	if d.origMode == "" {
		d.origMode = ResolveMode(setting, d.background)
	}
	d.list.Empty = "No themes match"
	d.list.setRows(rows)
	for _, r := range rows {
		if r.Mark && strings.HasPrefix(r.ID, modePrefix) {
			d.list.moveTo(r.ID)
		}
	}
	d.lastID = d.curID()
	return d
}

func (d *ThemeDialog) curID() string {
	r, _ := d.list.cur()
	return r.ID
}

// backgroundMode classifies the terminal background hint: "light", "dark" or a
// #rrggbb color. Anything else counts as dark.
func backgroundMode(bg string) string {
	switch {
	case bg == "light":
		return "light"
	case len(bg) == 7 && bg[0] == '#':
		var c [3]uint8
		for i := range c {
			v, err := strconv.ParseUint(bg[1+2*i:3+2*i], 16, 8)
			if err != nil {
				return "dark"
			}
			c[i] = uint8(v)
		}
		if theme.BackgroundMode(theme.RGB{R: c[0], G: c[1], B: c[2]}) == theme.Light {
			return "light"
		}
	}
	return "dark"
}

// ResolveMode returns the palette mode (light or dark) a theme setting selects
// on a terminal with the given background hint.
func ResolveMode(setting, background string) string {
	switch setting {
	case "light", "dark":
		return setting
	}
	return backgroundMode(background)
}

func (d *ThemeDialog) preview() {
	id := d.curID()
	if id == d.lastID {
		return
	}
	d.lastID = id
	p := ThemePreview{Mode: d.origMode, Name: d.origName}
	switch {
	case strings.HasPrefix(id, modePrefix):
		p.Mode = ResolveMode(strings.TrimPrefix(id, modePrefix), d.background)
	case strings.HasPrefix(id, themePrefix):
		p.Name = strings.TrimPrefix(id, themePrefix)
	default:
		return
	}
	d.previewed = true
	d.emit(p)
}

func (d *ThemeDialog) restore() {
	if d.previewed {
		d.previewed = false
		d.emit(ThemePreview{Mode: d.origMode, Name: d.origName})
	}
}

func pick(id string) ThemePick {
	if strings.HasPrefix(id, modePrefix) {
		return ThemePick{Setting: strings.TrimPrefix(id, modePrefix)}
	}
	return ThemePick{Name: strings.TrimPrefix(id, themePrefix)}
}

// Key implements Dialog.
func (d *ThemeDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		d.restore()
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok && !r.Disabled {
			return Result{Done: true, Accepted: true, Value: pick(r.ID)}
		}
	default:
		d.list.key(k)
		d.preview()
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *ThemeDialog) Mouse(m Mouse) Result {
	r, ok := d.list.mouse(m)
	if ok && !r.Disabled {
		return Result{Done: true, Accepted: true, Value: pick(r.ID)}
	}
	d.preview()
	return Result{}
}

// Render implements Dialog.
func (d *ThemeDialog) Render(w, h int) []string {
	return frame("Theme", d.list.lines(w, h-2), "enter choose  esc cancel", w, h)
}
