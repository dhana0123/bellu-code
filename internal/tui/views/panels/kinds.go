package panels

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Messages shown by the panels.
const (
	NoChanges      = "No changes: this session has no changed files."
	NoFiles        = "This folder is empty."
	NoTasks        = "No background tasks."
	NoQueue        = "No queued prompts."
	NoWorktrees    = "No worktrees."
	NoSchedules    = "No schedules."
	NoArtifacts    = "No artifacts."
	BinaryNoDiff   = "Binary file: no diff to show."
	NoPatch        = "No diff available for this file."
	contextBarCols = 24
)

// ContextData is the answer of the context panel request: the context window
// use and, when the statistics request also worked, the token statistics.
type ContextData struct {
	Usage    api.ContextUsage
	Stats    *api.SessionStats
	StatsErr string
}

// TasksData is the answer of the background tasks request.
type TasksData struct {
	Children  []api.BackgroundChild
	Shells    []api.ShellInfo
	ShellsErr string
}

// ---- changes ----

// NewChanges creates the changes panel (Requirement 10.6): the files changed in
// the session with the added and removed line counts ("binary" for binary
// files), the diff of the selected file, and a message when nothing changed.
func NewChanges(session string, prof theme.Profile) *Panel {
	p := newPanel(KindChanges, "Changes", session, prof)
	p.empty = NoChanges
	p.apply = func(p *Panel, _ string, data any) {
		files, _ := data.([]wire.FileChange)
		p.rows = p.rows[:0]
		add, del := 0, 0
		for _, f := range files {
			p.rows = append(p.rows, row{text: changeLine(f), data: f})
			add, del = add+f.Additions, del+f.Deletions
		}
		p.head = nil
		if len(files) > 0 {
			p.head = []string{fmt.Sprintf("%d changed files  +%d -%d", len(files), add, del)}
		}
	}
	p.enter = func(p *Panel, r row) {
		f, ok := r.data.(wire.FileChange)
		if !ok {
			return
		}
		p.view = &viewer{title: f.Path, lines: func(w int) []string { return diffLines(f, w, p.prof, p.diffWrap) }}
	}
	p.request("list", "the changed files")
	return p
}

func changeLine(f wire.FileChange) string {
	mark := " "
	if f.Status != "" {
		mark = strings.ToUpper(f.Status[:1])
	}
	counts := fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
	if f.Binary {
		counts = "binary"
	}
	return fmt.Sprintf("%s  %s  %s", mark, f.Path, counts)
}

func diffLines(f wire.FileChange, w int, prof theme.Profile, wrap bool) []string {
	switch {
	case f.Binary:
		return []string{BinaryNoDiff}
	case strings.TrimSpace(f.Patch) == "":
		return []string{NoPatch}
	}
	return timeline.RenderDiffWrap(f.Patch, w, wrap, prof)
}

// ---- files ----

// NewFiles creates the file tree and file viewer (Requirement 10.5). Enter opens
// a folder or a file, Left goes to the parent folder.
func NewFiles(session string, prof theme.Profile) *Panel {
	p := newPanel(KindFiles, "Files", session, prof)
	p.empty = NoFiles
	cwd := ""
	p.apply = func(p *Panel, req string, data any) {
		switch v := data.(type) {
		case api.TreeListing:
			cwd = v.Path
			p.rows = p.rows[:0]
			if cwd != "" {
				p.rows = append(p.rows, row{text: "▸ ..", data: api.TreeEntry{Name: "..", Path: parentOf(cwd), Dir: true}})
			}
			for _, e := range v.Entries {
				text := "  " + e.Name
				if e.Dir {
					text = "▸ " + e.Name + "/"
				}
				p.rows = append(p.rows, row{text: text, data: e})
			}
			p.head = []string{"/" + cwd}
			if v.Truncated {
				p.head = append(p.head, "(only the first entries are listed)")
			}
			p.cursor, p.top = 0, 0
		case api.FileContent:
			name := strings.TrimPrefix(req, "file:")
			p.view = &viewer{title: name, lines: func(w int) []string { return fileLines(v, w) }}
		}
	}
	p.enter = func(p *Panel, r row) {
		e, ok := r.data.(api.TreeEntry)
		switch {
		case !ok:
		case e.Dir:
			p.request("tree:"+e.Path, "the folder "+displayDir(e.Path))
		default:
			p.request("file:"+e.Path, "the file "+e.Path)
		}
	}
	p.back = func(p *Panel) bool {
		if cwd == "" {
			return false
		}
		p.request("tree:"+parentOf(cwd), "the folder "+displayDir(parentOf(cwd)))
		return true
	}
	p.request("tree:", "the file tree")
	return p
}

func parentOf(dir string) string {
	d := path.Dir(dir)
	if d == "." || d == "/" {
		return ""
	}
	return d
}

func displayDir(d string) string { return "/" + d }

func fileLines(f api.FileContent, w int) []string {
	if f.Binary {
		return []string{fmt.Sprintf("Binary file, %d bytes: not shown.", f.Size)}
	}
	lines := strings.Split(strings.TrimSuffix(f.Content, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, "\t", "    ")
	}
	if f.Truncated {
		lines = append(lines, "", fmt.Sprintf("[truncated: the file is %d bytes]", f.Size))
	}
	return lines
}

// ---- context and token statistics ----

// NewContext creates the context and token statistics panel (Requirement 10.5).
func NewContext(session string, prof theme.Profile) *Panel {
	p := newPanel(KindContext, "Context", session, prof)
	p.plain = true
	p.hint = "up/down scroll  r reload  esc close"
	p.apply = func(p *Panel, _ string, data any) {
		d, _ := data.(ContextData)
		p.rows = nil
		for _, l := range contextLines(d) {
			p.rows = append(p.rows, row{text: l})
		}
	}
	p.request("list", "the context usage")
	return p
}

func contextLines(d ContextData) []string {
	u := d.Usage
	var out []string
	model := u.Model
	if model == "" {
		model = "none"
	}
	out = append(out, "Model: "+model)
	if u.Limit > 0 {
		pct := u.Used * 100 / u.Limit
		filled := min(contextBarCols, u.Used*contextBarCols/u.Limit)
		out = append(out, fmt.Sprintf("Context: %d of %d tokens (%d%%)  %s", u.Used, u.Limit, pct, bar(filled, contextBarCols)))
	} else {
		out = append(out, fmt.Sprintf("Context: %d tokens (window unknown)", u.Used))
	}
	if u.Measured {
		out = append(out, "  measured from the last provider step")
	} else {
		out = append(out, "  estimated")
	}
	for _, part := range u.Parts {
		pct := 0
		if u.Used > 0 {
			pct = part.Tokens * 100 / u.Used
		}
		out = append(out, fmt.Sprintf("  %-14s %8d  %3d%%", part.Kind, part.Tokens, pct))
	}
	out = append(out, "", "Token statistics")
	switch {
	case d.Stats != nil:
		s := d.Stats
		out = append(out,
			fmt.Sprintf("  input        %d", s.Input),
			fmt.Sprintf("  output       %d", s.Output),
			fmt.Sprintf("  reasoning    %d", s.Reasoning),
			fmt.Sprintf("  cache read   %d", s.CacheRead),
			fmt.Sprintf("  cache write  %d", s.CacheWrite),
			fmt.Sprintf("  messages     %d from you, %d from the assistant", s.UserMessages, s.AssistantMessages),
			fmt.Sprintf("  cost         $%.4f", s.Cost))
	case d.StatsErr != "":
		out = append(out, "  ! could not load the statistics: "+d.StatsErr)
	default:
		out = append(out, "  none")
	}
	return out
}

func bar(filled, total int) string {
	return "[" + strings.Repeat("#", filled) + strings.Repeat(".", total-filled) + "]"
}

// ---- background tasks ----

// NewTasks creates the background tasks panel: subagents and shell commands
// that run without the Composer waiting for them (Requirement 10.5).
func NewTasks(session string, prof theme.Profile) *Panel {
	p := newPanel(KindTasks, "Background tasks", session, prof)
	p.plain = true
	p.empty = NoTasks
	p.hint = "up/down scroll  r reload  esc close"
	p.apply = func(p *Panel, _ string, data any) {
		d, _ := data.(TasksData)
		p.rows = nil
		if len(d.Children) > 0 {
			p.rows = append(p.rows, row{text: fmt.Sprintf("Subagents (%d)", len(d.Children))})
			for _, c := range d.Children {
				p.rows = append(p.rows, row{text: fmt.Sprintf("  %s  session %s  running", c.Agent, c.SessionID)})
			}
		}
		var shells []api.ShellInfo
		for _, s := range d.Shells {
			if s.SessionID == p.session {
				shells = append(shells, s)
			}
		}
		if len(shells) > 0 {
			p.rows = append(p.rows, row{text: fmt.Sprintf("Shell commands (%d)", len(shells))})
			for _, s := range shells {
				status := s.Status
				if s.ExitCode != nil {
					status += fmt.Sprintf(" (exit %d)", *s.ExitCode)
				}
				p.rows = append(p.rows, row{text: fmt.Sprintf("  %s  %s", status, oneLine(s.Command))})
			}
		}
		if d.ShellsErr != "" {
			p.rows = append(p.rows, row{text: "! could not load the shell commands: " + d.ShellsErr})
		}
	}
	p.request("list", "the background tasks")
	return p
}

// ---- queued prompts ----

// NewQueue creates the queued prompts panel (Requirement 5.14): the prompts the
// Core holds for the session, in submission order, as a composer.Queue.
func NewQueue(session string, prof theme.Profile) *Panel {
	p := newPanel(KindQueue, "Queued prompts", session, prof)
	p.plain = true
	p.empty = NoQueue
	p.hint = "up/down scroll  r reload  esc close"
	p.apply = func(p *Panel, _ string, data any) {
		items, _ := data.([]api.InboxItem)
		q, hidden := BuildQueue(items)
		p.rows = nil
		for i, r := range q.Items() {
			p.rows = append(p.rows, row{text: fmt.Sprintf("%2d. %s", i+1, oneLine(r.Text))})
		}
		if hidden > 0 {
			p.rows = append(p.rows, row{text: fmt.Sprintf("    +%d more not shown", hidden)})
		}
	}
	p.request("list", "the queued prompts")
	return p
}

// BuildQueue orders the pending prompts of an inbox by their sequence number
// and puts them in a composer.Queue. hidden counts the prompts beyond the
// queue limit.
func BuildQueue(items []api.InboxItem) (q composer.Queue, hidden int) {
	var pending []api.InboxItem
	for _, it := range items {
		if it.Status == "pending" && (it.Kind == "" || it.Kind == "prompt") {
			pending = append(pending, it)
		}
	}
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].Seq < pending[j].Seq })
	for _, it := range pending {
		if err := q.Add(composer.PromptRequest{Text: it.Text}); err != nil {
			hidden++
		}
	}
	return q, hidden
}

// ---- worktrees ----

// NewWorktrees creates the worktrees panel of the session's project.
func NewWorktrees(session, project string, prof theme.Profile) *Panel {
	p := newPanel(KindWorktrees, "Worktrees", session, prof)
	p.project = project
	p.plain = true
	p.empty = NoWorktrees
	p.hint = "up/down scroll  r reload  esc close"
	p.apply = func(p *Panel, _ string, data any) {
		list, _ := data.([]api.Worktree)
		p.rows = nil
		for _, w := range list {
			head := w.Head
			if len(head) > 8 {
				head = head[:8]
			}
			var f []string
			for _, v := range []string{w.Branch, head, w.Directory} {
				if v != "" {
					f = append(f, v)
				}
			}
			p.rows = append(p.rows, row{text: strings.Join(f, "  ")})
		}
	}
	p.request("list", "the worktrees")
	return p
}

// ---- schedules ----

// NewSchedules creates the schedules panel of the session. Enter shows the
// prompt and the last outcome.
func NewSchedules(session string, prof theme.Profile) *Panel {
	p := newPanel(KindSchedules, "Schedules", session, prof)
	p.empty = NoSchedules
	p.apply = func(p *Panel, _ string, data any) {
		list, _ := data.([]api.Schedule)
		p.rows = nil
		for _, s := range list {
			p.rows = append(p.rows, row{text: scheduleLine(s), data: s})
		}
	}
	p.enter = func(p *Panel, r row) {
		s, ok := r.data.(api.Schedule)
		if !ok {
			return
		}
		p.view = &viewer{title: scheduleName(s), lines: func(w int) []string { return scheduleDetail(s, w) }}
	}
	p.request("list", "the schedules")
	return p
}

func scheduleName(s api.Schedule) string {
	if s.Name != "" {
		return s.Name
	}
	return s.ID
}

func scheduleWhen(w api.ScheduleWhen) string {
	switch {
	case w.Cron != "":
		return "cron " + w.Cron
	case w.Every != "":
		return "every " + w.Every
	case w.In != "":
		return "in " + w.In
	case w.At != "":
		return "at " + w.At
	}
	return "-"
}

func scheduleLine(s api.Schedule) string {
	next := ""
	if s.NextDue > 0 {
		next = "  next " + time.UnixMilli(s.NextDue).UTC().Format("2006-01-02 15:04 UTC")
	}
	return fmt.Sprintf("%s  %s  %s%s", scheduleName(s), scheduleWhen(s.When), s.Status, next)
}

func scheduleDetail(s api.Schedule, w int) []string {
	out := []string{"Name: " + scheduleName(s), "When: " + scheduleWhen(s.When), "Status: " + s.Status,
		fmt.Sprintf("Runs: %d", s.RunCount)}
	if s.LastOutcome != "" {
		out = append(out, "Last outcome: "+s.LastOutcome)
	}
	if s.LastError != "" {
		out = append(out, "Last error: "+s.LastError)
	}
	out = append(out, "", "Prompt:")
	return append(out, render.Wrap(s.Prompt, max(w, 1))...)
}

// ---- artifacts ----

// NewArtifacts creates the artifacts panel of the session. Enter shows the
// entry file of the artifact.
func NewArtifacts(session string, prof theme.Profile) *Panel {
	p := newPanel(KindArtifacts, "Artifacts", session, prof)
	p.empty = NoArtifacts
	titles := map[string]string{}
	p.apply = func(p *Panel, req string, data any) {
		switch v := data.(type) {
		case []api.Artifact:
			p.rows = nil
			for _, a := range v {
				titles[a.ID] = a.Title
				title := a.Title
				if title == "" {
					title = a.ID
				}
				p.rows = append(p.rows, row{text: fmt.Sprintf("%s  v%d  %s  (%d files)", title, a.Version, a.Entry, len(a.Files)), data: a})
			}
		case api.ArtifactPreview:
			id := strings.TrimPrefix(req, "preview:")
			p.view = &viewer{title: titles[id], lines: func(w int) []string { return previewLines(v) }}
		}
	}
	p.enter = func(p *Panel, r row) {
		if a, ok := r.data.(api.Artifact); ok {
			p.request("preview:"+a.ID, "the artifact "+a.Title)
		}
	}
	p.request("list", "the artifacts")
	return p
}

func previewLines(v api.ArtifactPreview) []string {
	if v.Encoding != "" && v.Encoding != "utf-8" && v.Encoding != "utf8" && v.Encoding != "text" {
		return []string{fmt.Sprintf("%s content (%s): not shown.", v.ContentType, v.Encoding)}
	}
	return strings.Split(strings.TrimSuffix(v.Content, "\n"), "\n")
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	return s
}
