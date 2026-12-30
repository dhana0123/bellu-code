package dialogs

import (
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// StatusTimeout is how long the status data may take before the sections that
// have not answered show an error (Requirement 13.12).
const StatusTimeout = 10 * time.Second

// Section names of the status dialog, in display order.
const (
	SectionCore      = "Core"
	SectionProviders = "Providers"
	SectionMCP       = "MCP servers"
	SectionPlugins   = "Plugins"
	SectionConfig    = "Configuration"
)

// StatusSectionNames lists the sections in display order.
func StatusSectionNames() []string {
	return []string{SectionCore, SectionProviders, SectionMCP, SectionPlugins, SectionConfig}
}

// StatusDialog shows the Core version, the connected providers, the MCP servers
// with their state, the plugins and the loaded configuration paths
// (Requirement 13.11). A section that failed or timed out shows an error line
// while the other sections keep their data (13.12).
type StatusDialog struct {
	emitter
	sections []StatusSection
	loaded   bool
	top      int
}

// NewStatusDialog creates the dialog and asks the app for the data.
func NewStatusDialog() *StatusDialog {
	d := &StatusDialog{}
	d.effect(EffLoadStatus)
	return d
}

// Sections returns the sections as last loaded; nil while loading.
func (d *StatusDialog) Sections() []StatusSection { return d.sections }

// Loaded reports whether the data has arrived.
func (d *StatusDialog) Loaded() bool { return d.loaded }

// Key implements Dialog.
func (d *StatusDialog) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"):
		return Result{Done: true}
	case k.Is("ctrl+r"):
		d.loaded, d.sections = false, nil
		d.effect(EffLoadStatus)
	case k.Is("up"):
		d.top--
	case k.Is("down"):
		d.top++
	case k.Is("pgup"):
		d.top -= 8
	case k.Is("pgdn"):
		d.top += 8
	}
	return Result{}
}

// Update implements Updater.
func (d *StatusDialog) Update(msg any) Result {
	if v, ok := msg.(StatusLoaded); ok {
		d.sections, d.loaded = v.Sections, true
	}
	return Result{}
}

// Mouse implements MouseHandler: the wheel scrolls.
func (d *StatusDialog) Mouse(m Mouse) Result {
	d.top += m.Wheel
	return Result{}
}

func (d *StatusDialog) lines(w int) []string {
	if !d.loaded {
		return []string{fit("  Loading status…", w)}
	}
	var out []string
	for _, s := range d.sections {
		out = append(out, fit(s.Name, w))
		if s.Err != "" {
			out = append(out, fit("  ! "+s.Err, w))
		}
		if s.Err == "" && len(s.Lines) == 0 {
			out = append(out, fit("  none", w))
		}
		for _, l := range s.Lines {
			out = append(out, fit("  "+render.Truncate(l, w-2), w))
		}
	}
	return out
}

// Render implements Dialog.
func (d *StatusDialog) Render(w, h int) []string {
	all := d.lines(w)
	room := h - 2
	if room < 1 {
		room = 1
	}
	if d.top > len(all)-room {
		d.top = len(all) - room
	}
	if d.top < 0 {
		d.top = 0
	}
	end := d.top + room
	if end > len(all) {
		end = len(all)
	}
	return frame("Status", all[d.top:end], "up/down scroll  ctrl+r reload  esc close", w, h)
}
