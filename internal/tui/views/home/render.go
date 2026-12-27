package home

import (
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// Logo is the text logo. The first rune is drawn in the primary color.
const (
	logoMark = "▌"
	logoText = "bellu code"
)

const maxContentW = 76

func paint(env app.Env, noColor bool, tok theme.Token, s string) string {
	t := theme.Or(env.State.Theme.Colors)
	if noColor || t == nil || s == "" {
		return s
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	c, err := t.ColorAt(mode, tok, theme.Truecolor)
	if err != nil {
		return s
	}
	return render.FG(c.R, c.G, c.B) + s + "\x1b[0m"
}

// Age formats a last-updated time (unix ms) like the Web_App: "just now",
// "5m ago", "3h ago", "2d ago", and the date after a week.
func Age(ms int64, now time.Time) string {
	sec := int64(now.Sub(time.UnixMilli(ms)) / time.Second)
	if sec < 0 {
		sec = 0
	}
	switch {
	case sec < 60:
		return "just now"
	case sec < 3600:
		return itoa(sec/60) + "m ago"
	case sec < 86400:
		return itoa(sec/3600) + "h ago"
	case sec < 7*86400:
		return itoa(sec/86400) + "d ago"
	}
	return time.UnixMilli(ms).In(now.Location()).Format("2006-01-02")
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// clip cuts s to at most w cells without an ellipsis.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		rw := render.Width(string(r))
		if n+rw > w {
			break
		}
		b.WriteRune(r)
		n += rw
	}
	return b.String()
}

func pad(s string, w int) string {
	if d := w - render.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func versionText(v string) string {
	switch {
	case v == "":
		return "dev"
	case v[0] >= '0' && v[0] <= '9':
		return "v" + v
	}
	return v
}

func (v *View) projectPath(env app.Env) string {
	if v.opts.Path != "" {
		return v.opts.Path
	}
	if len(env.State.Projects) > 0 {
		return env.State.Projects[0].Path
	}
	return ""
}

// Render implements app.View. It returns exactly h rows of at most w cells.
func (v *View) Render(env app.Env, w, h int) []string {
	v.sync(env)
	v.hits = v.hits[:0]
	if w <= 0 || h <= 0 {
		return nil
	}
	cw := min(w-2, maxContentW)
	if cw < 1 {
		cw = w
	}
	left := (w - cw) / 2
	ind := strings.Repeat(" ", left)
	nc := v.opts.NoColor
	weak := func(s string) string { return paint(env, nc, "text-weak", s) }
	out := make([]string, 0, h)
	emit := func(s string) { out = append(out, ind+render.Truncate(s, cw)) }

	// Fixed rows: version always, then the prompt.
	budget := h - 1
	composerRows := v.composerRows(env, cw, budget)
	if budget-len(composerRows) >= 2 {
		// agent, model and variant below the input; no context usage (Requirement 21.50)
		painter := composerui.Painter(func(tok theme.Token, t string) string { return paint(env, nc, tok, t) })
		if f := composerui.Footer(env.State, "", cw, painter); f != "" {
			composerRows = append(composerRows, f)
		}
	}
	budget -= len(composerRows)
	popupRows := v.ui.Rows(cw, min(composerui.MaxRows, max(budget-1, 0)))
	budget -= len(popupRows)

	// Notices.
	var notices []string
	var noticeAction []bool
	if providerMissing(env.State) {
		notices = append(notices, paint(env, nc, "primary", "!")+" No provider is connected. "+weak(chordAction+": connect a provider"))
		noticeAction = append(noticeAction, true)
	}
	setupRow, setupReplaces := v.setupNotice(env)
	if setupRow != "" {
		notices = append(notices, setupRow)
		noticeAction = append(noticeAction, true)
	}
	if !setupReplaces && setupIncomplete(env.State) {
		notices = append(notices, "Getting started: "+setupText(env.State)+" "+weak("("+chordAction+")"))
		noticeAction = append(noticeAction, true)
	}
	if v.starting {
		notices = append(notices, weak("Starting session…"))
		noticeAction = append(noticeAction, false)
	} else if v.startErr != "" {
		notices = append(notices, paint(env, nc, "error", "x "+v.startErr))
		noticeAction = append(noticeAction, false)
	}
	showNotices := notices
	if len(showNotices) > budget {
		showNotices = showNotices[:max(budget, 0)]
	}
	budget -= len(showNotices)

	showPath := budget >= 1
	if showPath {
		budget--
	}
	showLogo := budget >= 1
	if showLogo {
		budget--
	}

	list := v.sessions(env)
	listRows, listHits := v.sessionBlock(env, cw, budget, list)
	budget -= len(listRows)
	gapTop := showLogo && budget >= 1
	if gapTop {
		budget--
	}
	gapList := len(listRows) > 0 && budget >= 1

	if showLogo {
		emit(paint(env, nc, "primary", logoMark) + " " + logoText)
	}
	if gapTop {
		emit("")
	}
	if showPath {
		emit(weak(render.Truncate(v.projectPath(env), cw)))
	}
	out = append(out, indentAll(ind, composerRows)...)
	out = append(out, indentAll(ind, popupRows)...)
	for i, n := range showNotices {
		if noticeAction[i] {
			v.hits = append(v.hits, hit{row: len(out), action: true})
		}
		emit(render.Truncate(n, cw))
	}
	if gapList {
		emit("")
	}
	for i, r := range listRows {
		if id := listHits[i]; id != "" {
			v.hits = append(v.hits, hit{row: len(out), sessionID: id})
		}
		emit(r)
	}
	for len(out) < h-1 {
		out = append(out, "")
	}
	out = append(out[:min(len(out), h-1)], ind+render.Truncate(weak(versionText(v.opts.Version)), cw))
	return out
}

func indentAll(ind string, rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ind + r
	}
	return out
}

func setupText(st store.State) string {
	var parts []string
	if !st.Setup.HasProvider {
		parts = append(parts, "connect a provider")
	}
	parts = append(parts, st.Setup.Notices...)
	if len(parts) == 0 {
		parts = append(parts, "finish setup")
	}
	return strings.Join(parts, "; ")
}

// composerRows draws the prompt: a rule and up to five input lines, fewer when
// the height is short. With a budget of one row only the input line shows.
func (v *View) composerRows(env app.Env, cw, budget int) []string {
	nc := v.opts.NoColor
	in := v.input(env)
	text := in.Display()
	lines := strings.Split(text, "\n")
	line, col := in.DisplayCursor()
	if line >= len(lines) {
		line = len(lines) - 1
	}
	rule := budget >= 2
	maxLines := budget
	if rule {
		maxLines--
	}
	maxLines = max(1, min(maxLines, 5))
	start := 0
	if len(lines) > maxLines {
		start = max(0, min(line-maxLines+1, len(lines)-maxLines))
		if line < start {
			start = line
		}
		lines = lines[start:min(len(lines), start+maxLines)]
	}
	var rows []string
	if rule {
		rows = append(rows, paint(env, nc, "text-weak", strings.Repeat("─", cw)))
	}
	avail := max(cw-2, 1)
	for i, l := range lines {
		prefix := "  "
		if start+i == 0 {
			prefix = paint(env, nc, "primary", ">") + " "
		}
		rs := []rune(l)
		cur := start+i == line
		c := min(col, len(rs))
		from := 0
		if cur && c >= avail {
			from = c - avail + 1
		}
		if from > len(rs) {
			from = len(rs)
		}
		vis := rs[from:]
		switch {
		case text == "":
			rows = append(rows, prefix+"\x1b[7m \x1b[0m"+paint(env, nc, "text-weak", clip("Ask anything…", avail-1)))
		case cur:
			before := clip(string(vis[:c-from]), avail-1)
			rest := ""
			ch := " "
			if c < len(rs) {
				ch = string(rs[c])
				rest = clip(string(rs[c+1:]), avail-render.Width(before)-render.Width(ch))
			}
			rows = append(rows, prefix+before+"\x1b[7m"+ch+"\x1b[0m"+rest)
		default:
			rows = append(rows, prefix+clip(string(vis), avail))
		}
	}
	if len(in.PendingAttachments()) > 0 && !nc {
		// The mark of a pending attachment chip is drawn in `warning` (Requirement 21.47).
		for i := range rows {
			rows[i] = strings.ReplaceAll(rows[i], composer.PendingMark, paint(env, nc, "warning", composer.PendingMark))
		}
	}
	if env.LeaderPending {
		// A pending leader sequence dims the prompt text, not its rule (Requirement 6.3).
		for i := range rows {
			if i == 0 && rule {
				continue
			}
			rows[i] = render.Dim(rows[i])
		}
	}
	return rows
}

// sessionBlock draws the list in at most budget rows. ids has one entry per
// row, "" for rows that are not sessions.
func (v *View) sessionBlock(env app.Env, cw, budget int, list []store.SessionSummary) (rows, ids []string) {
	if budget < 1 {
		return nil, nil
	}
	nc := v.opts.NoColor
	weak := func(s string) string { return paint(env, nc, "text-weak", s) }
	ls := v.ctrl.listState()
	add := func(s, id string) { rows, ids = append(rows, s), append(ids, id) }
	header := budget >= 2
	if header {
		add(weak("Recent sessions"), "")
	}
	room := budget
	if header {
		room--
	}
	switch {
	case len(list) == 0 && ls.err != "":
		add(paint(env, nc, "error", "Could not load sessions: "+ls.err+" ")+weak("("+chordRefresh+" to retry)"), "")
		return
	case len(list) == 0 && !ls.loaded:
		add(weak("Loading sessions…"), "")
		return
	case len(list) == 0:
		add(weak("No sessions yet. Type a prompt to start one."), "")
		return
	}
	// A stale list with a failed reload keeps its rows; the error takes the last row.
	if ls.err != "" && room > 1 {
		room--
		defer func() {
			rows = append(rows, paint(env, nc, "error", "Could not reload sessions ")+weak("("+chordRefresh+" to retry)"))
			ids = append(ids, "")
		}()
	}
	sel := v.selIndex(list)
	if sel < 0 {
		v.selID = ""
	}
	n := len(list)
	if room > n {
		room = n
	}
	if sel >= 0 {
		if sel < v.top {
			v.top = sel
		}
		if sel >= v.top+room {
			v.top = sel - room + 1
		}
	}
	v.top = max(0, min(v.top, n-room))
	ageW := 0
	ages := make([]string, n)
	for i, s := range list {
		ages[i] = Age(s.TimeUpdated, env.Now)
		ageW = max(ageW, render.Width(ages[i]))
	}
	tw := cw - 2 - ageW - 1
	if tw < 8 {
		ageW, tw = 0, cw-2
	}
	for i := v.top; i < v.top+room; i++ {
		s := list[i]
		title := strings.Join(strings.Fields(s.Title), " ")
		if title == "" {
			title = "Untitled session"
		}
		// The pending badge takes the end of the title cell (Requirement 21.16).
		badge, tcell := app.PendingRowBadge(env.State.PendingCount(s.ID)), max(tw, 1)
		if bw := render.Width(badge); bw > 0 && tcell-bw-1 >= 4 {
			tcell -= bw + 1
		} else {
			badge = ""
		}
		title = pad(render.Truncate(title, tcell), tcell)
		if badge != "" {
			title += " " + paint(env, nc, "warning", badge)
		}
		age := ""
		if ageW > 0 {
			age = " " + weak(pad(ages[i], ageW))
			if s.Busy {
				age = " " + paint(env, nc, "primary", pad(ages[i], ageW))
			}
		}
		if i == sel {
			if nc {
				add("\x1b[7m> "+title+stripSGR(age)+"\x1b[0m", s.ID)
			} else {
				add(paint(env, nc, "primary", ">")+" \x1b[1m"+title+"\x1b[0m"+age, s.ID)
			}
		} else {
			add("  "+title+age, s.ID)
		}
	}
	return
}

func stripSGR(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
