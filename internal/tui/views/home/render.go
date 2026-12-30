package home

import (
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// Logo is the text logo. The first rune is drawn in the primary color.
const (
	logoMark = "❯"
	logoText = "bellu code"
)

const maxContentW = 75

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

// Layout sizes of the reference home page.
const (
	maxSpacer     = 3  // shrinkable rows above the logo
	narrowW       = 44 // below this width the page pads by 1 column and drops the footer line
	footerMinRows = 14 // below this height the footer line is hidden
)

// Placeholder examples of the Composer. The first of each list is the default
// until the example is rotated.
var (
	placeholderNormal = []string{"Fix a TODO in the codebase", "What is the tech stack of this project?", "Fix broken tests"}
	placeholderShell  = []string{"ls -la", "git status", "pwd"}
)

// placeholder is the text of the empty Composer. Shell mode is a prompt that
// holds only the `!` mark.
func (v *View) placeholder(text string) string {
	if text == "!" {
		return "Run a command… \"" + placeholderShell[v.shellIdx%len(placeholderShell)] + "\""
	}
	return "Ask anything… \"" + placeholderNormal[v.phIdx%len(placeholderNormal)] + "\""
}

// rotate picks new examples. The reference page picks them at random when the
// page opens and when shell mode starts; a nil Options.Rand keeps index 0.
func (v *View) rotate() {
	if v.opts.Rand == nil {
		return
	}
	v.phIdx = v.opts.Rand(len(placeholderNormal))
	v.shellIdx = v.opts.Rand(len(placeholderShell))
}

func trimV(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "v") }

// updateNotice is the text under the logo and whether an update was installed.
func updateNotice(u *store.UpdateBanner) (cmd, rest string, ok bool) {
	if u == nil || trimV(u.Version) == "" {
		return "", "", false
	}
	if u.Installed {
		return "/exit", " restart to use v" + trimV(u.Version), true
	}
	return "/update", " to install v" + trimV(u.Version), true
}

// mcpCounts reads the MCP servers last loaded from GET /api/mcp.
func mcpCounts() (total, connected, failed int) {
	for _, s := range app.SidebarMCPServers() {
		total++
		switch s.Status {
		case "connected":
			connected++
		case "failed":
			failed++
		}
	}
	return
}

// Hit kinds.
const (
	hitOnboard = iota + 1
	hitUpdate
	hitMCP
	hitAgent
	hitModel
	hitAttach
	hitIntel
	hitOwnGraph
)

// Render implements app.View. It returns exactly h rows of at most w cells.
func (v *View) Render(env app.Env, w, h int) []string {
	v.sync(env)
	v.hits = v.hits[:0]
	if w <= 0 || h <= 0 {
		return nil
	}
	nc := v.opts.NoColor
	weak := func(s string) string { return paint(env, nc, "text-weak", s) }
	base := func(s string) string { return paint(env, nc, "text-strong", s) }
	pad1 := 2
	if w < narrowW {
		pad1 = 1
	}
	cw := min(w-2*pad1, maxContentW)
	if cw < 1 {
		cw = w
	}
	left := (w - cw) / 2
	ind := strings.Repeat(" ", left)
	emit := func(s string) string { return ind + render.Truncate(s, cw) }

	// Footer area: the footer line, or only the onboarding hint on a small terminal.
	onboard := providerMissing(env.State) || (v.setup.loaded && !SetupHidden(v.setup.status) && !v.setup.status.Steps.Provider)
	footerLine := h >= footerMinRows && w >= narrowW
	footerH := 0
	switch {
	case footerLine && h < 16:
		footerH = 1
	case footerLine:
		footerH = 3
	case onboard:
		footerH = 1
	}
	avail := h - footerH

	// Group rows, granted in priority order while there is room.
	rem := avail
	grant := func(n int) bool {
		if rem >= n {
			rem -= n
			return true
		}
		return false
	}
	grant(1) // at least one input line
	// The Composer box (top edge, blank row, chip row, bottom edge) comes
	// before everything else but the input line.
	boxed := cw >= 20 && grant(4)
	showAgent := boxed || grant(1)
	showLogo := grant(1)
	showLogo2 := showLogo && w >= wordmarkW+4 && grant(2)
	// The big dotted logo needs four rows more than the small one.
	showLogoBig := showLogo2 && w >= dotLogoW+4 && h >= 24 && grant(dotRows-3)
	startErr := v.startErr != ""
	showErr := startErr && grant(1)
	ucmd, urest, hasUpdate := updateNotice(env.State.Update)
	showUpdate := hasUpdate && grant(1)
	hints := w >= narrowW && env.State.Prefs.Bool(prefs.KeyShortcutHints)
	showHints := hints && grant(1)
	// The Bellu Intel banner under the Composer while scans use the basic
	// source, as on the Web_App new session page.
	iLead, iNote, iActs, hasIntel := v.intelStrip()
	showIntel := hasIntel && cw >= 40 && grant(6)
	showRule := boxed || grant(1)
	gapPrompt := grant(1)
	gapLogo := showLogo && grant(1)
	extraLines := 0
	for extraLines < 4 && grant(1) {
		extraLines++
	}
	spacer := 0
	for spacer < maxSpacer && grant(1) {
		spacer++
	}
	inputBudget := 1 + extraLines
	if showRule {
		inputBudget++
	}
	composerRows := v.composerRows(env, cw, inputBudget)
	painter := composerui.Painter(func(tok theme.Token, t string) string { return paint(env, nc, tok, t) })
	var chips []composerui.Chip
	chipAt := -1
	if boxed {
		bar := paint(env, nc, "primary", "▎") + " "
		inner := make([]string, len(composerRows))
		for i, r := range composerRows {
			inner[i] = strings.TrimPrefix(r, bar)
		}
		row, cs := composerui.ChipRow(env.State, "", cw-4, painter)
		composerRows, chipAt = composerui.BoxFill(inner, row, cw, painter, render.TokenBGSGR(homeProfile(env, nc), "surface-raised-base"))
		chips = cs
	}

	var group []string // rows of the group, each already indented
	var hits []hit     // rows relative to the group
	for i := 0; i < spacer; i++ {
		group = append(group, "")
	}
	if showLogo {
		// The brand logo: the red icon tile, then the wordmark "Bellu Code"
		// in the strong text (white on dark, black on light), three rows of
		// block letters. Narrow or short screens get the name as text.
		if showLogoBig {
			ind := strings.Repeat(" ", max((w-dotLogoW)/2, 0))
			for _, l := range dotLogo(env, nc) {
				group = append(group, ind+l)
			}
		} else if showLogo2 && w >= wordmarkW+4 {
			ind := strings.Repeat(" ", max((w-wordmarkW)/2, 0))
			for i := range wordBellu {
				group = append(group, ind+paint(env, nc, "text-weak", wordBellu[i])+"  "+paint(env, nc, "primary", wordCode[i]))
			}
		} else {
			name := paint(env, nc, "text-weak", "\x1b[1mbellu\x1b[22m") + " " + paint(env, nc, "primary", "\x1b[1mcode\x1b[22m")
			group = append(group, strings.Repeat(" ", max((w-render.Width(logoText))/2, 0))+name)
		}
	}
	if gapLogo {
		group = append(group, "")
	}
	if showUpdate {
		txt := paint(env, nc, "primary", ucmd) + weak(urest)
		tw := render.Width(ucmd + urest)
		hits = append(hits, hit{row: len(group), kind: hitUpdate})
		group = append(group, strings.Repeat(" ", max((w-tw)/2, 0))+render.Truncate(txt, w))
	}
	if gapPrompt {
		group = append(group, "")
	}
	composerStart := len(group)
	group = append(group, indentAll(ind, composerRows)...)
	if chipAt >= 0 {
		for _, c := range chips {
			hits = append(hits, hit{row: composerStart + chipAt, kind: chipKind(c.Kind), x0: left + 2 + c.X0, x1: left + 2 + c.X1})
		}
	}
	if showAgent && !boxed {
		bar := paint(env, nc, "primary", "▎")
		group = append(group, ind+bar)
		if f := composerui.Footer(env.State, "", cw-2, painter); f != "" {
			group = append(group, ind+bar+" "+f)
		} else {
			group = append(group, ind+bar)
		}
	}
	if showHints {
		group = append(group, ind+hintRow(cw, homeProfile(env, nc), weak))
	}
	if showIntel {
		group = append(group, "")
		lines, btns := intelBanner(env, nc, cw, iLead, iNote, iActs)
		for _, b := range btns {
			hits = append(hits, hit{row: len(group) + b.row, kind: b.kind, x0: left + b.x0, x1: left + b.x1})
		}
		for _, l := range lines {
			group = append(group, ind+l)
		}
	}
	if showErr {
		group = append(group, emit(paint(env, nc, "error", "x "+v.startErr)))
	}
	_ = composerStart

	top := max((avail-len(group))/2, 0)
	out := make([]string, 0, h)
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	for _, g := range hits {
		g.row += top
		v.hits = append(v.hits, g)
	}
	out = append(out, group...)
	// The slash and mention popup overlays the free rows below the group.
	if below := avail - len(out); below > 0 {
		out = append(out, indentAll(ind, v.ui.PopupRows(cw, min(composerui.MaxRows, below), homeProfile(env, nc)))...)
	}
	for len(out) < avail {
		out = append(out, "")
	}
	out = out[:avail]

	// Footer area.
	if footerLine {
		if h >= 16 {
			out = append(out, "")
		}
		out = append(out, v.footerRow(env, w, onboard, base, weak, len(out)))
		if h >= 16 {
			out = append(out, "")
		}
	} else if onboard {
		v.hits = append(v.hits, hit{row: len(out), kind: hitOnboard})
		out = append(out, strings.Repeat(" ", pad1)+render.Truncate(onboardText(base, weak), w-pad1))
	}
	for len(out) < h {
		out = append(out, "")
	}
	return out[:h]
}

func onboardText(base, weak func(string) string) string {
	return base("Connect provider") + " " + weak("/connect")
}

// hintWidth is the width of the hint row of hints.
func hintWidth(prof theme.Profile, hints [][2]string) int {
	n := 0
	for i, h := range hints {
		if i > 0 {
			n += 2
		}
		n += composerui.KeyCapWidth(prof, h[0]) + 1 + render.Width(h[1])
	}
	return n
}

// homeProfile is the theme profile of the home view.
func homeProfile(env app.Env, nc bool) theme.Profile {
	p := theme.Profile{Theme: theme.Or(env.State.Theme.Colors), Mode: theme.Dark, Depth: theme.Truecolor, NoColor: nc}
	if env.State.Theme.Mode == "light" {
		p.Mode = theme.Light
	}
	return p
}

// hintRow is `shift+tab agents  ctrl+p commands` right-aligned in cw cells.
// Each key is a keycap: the key on a small gray chip.
func hintRow(cw int, prof theme.Profile, weak func(string) string) string {
	hints := [][2]string{{"ctrl+s", "sidebar"}, {"shift+tab", "agents"}, {"ctrl+p", "commands"}}
	// The sidebar hint goes first when the row is too narrow for all three.
	if hintWidth(prof, hints) > cw {
		hints = hints[1:]
	}
	var txt string
	width := 0
	for i, h := range hints {
		if i > 0 {
			txt += "  "
			width += 2
		}
		txt += composerui.KeyCap(prof, h[0]) + " " + weak(h[1])
		width += composerui.KeyCapWidth(prof, h[0]) + 1 + render.Width(h[1])
	}
	if width > cw {
		return ""
	}
	return strings.Repeat(" ", cw-width) + txt
}

// footerRow is the home footer line: the onboarding hint and the MCP count with
// `/mcps` on the left, the version on the right. The `/mcps` text shows from 64
// columns, the version from 64 columns (reference thresholds).
func (v *View) footerRow(env app.Env, w int, onboard bool, base, weak func(string) string, row int) string {
	nc := v.opts.NoColor
	const padX = 2
	var parts []string
	x := padX
	add := func(styled string, plainW int, kind int) {
		if len(parts) > 0 {
			x += 2
		}
		if kind != 0 {
			v.hits = append(v.hits, hit{row: row, kind: kind, x0: x, x1: x + plainW})
		}
		parts = append(parts, styled)
		x += plainW
	}
	if onboard {
		t := onboardText(base, weak)
		add(t, render.Width("Connect provider /connect"), hitOnboard)
	}
	if total, conn, failed := mcpCounts(); total > 0 {
		var label, plain string
		if failed > 0 {
			plain = "⊙ " + itoa(int64(failed)) + " MCP failed"
			label = paint(env, nc, "error", "⊙ ") + base(itoa(int64(failed))+" MCP failed")
		} else {
			tok := theme.Token("text-weak")
			if conn > 0 {
				tok = "success"
			}
			plain = "⊙ " + itoa(int64(conn)) + " MCP"
			label = paint(env, nc, tok, "⊙ ") + base(itoa(int64(conn))+" MCP")
		}
		if w >= 64 {
			label += " " + weak("/mcps")
			plain += " /mcps"
		}
		add(label, render.Width(plain), hitMCP)
	}
	left := strings.Join(parts, "  ")
	row0 := strings.Repeat(" ", padX) + left
	if w >= 64 {
		ver := versionText(v.opts.Version)
		vw := render.Width(ver)
		gap := w - padX - vw - render.Width(row0)
		if gap >= 1 {
			return row0 + strings.Repeat(" ", gap) + weak(ver)
		}
	}
	return render.Truncate(row0, w)
}

func indentAll(ind string, rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ind + r
	}
	return out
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
	avail := max(cw-2, 1)
	for i, l := range lines {
		prefix := paint(env, nc, "primary", "▎") + " "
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
			// An orange caret before the placeholder, as in the session composer.
			caret := "\x1b[7m \x1b[0m"
			if !nc {
				caret = paint(env, nc, "primary", "▏")
			}
			rows = append(rows, prefix+caret+paint(env, nc, "text-weak", clip(v.placeholder(text), avail-1)))
		case text == "!" && cur:
			rows = append(rows, prefix+"!\x1b[7m \x1b[0m"+paint(env, nc, "text-weak", clip(v.placeholder(text), avail-2)))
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
		// A pending leader sequence dims the prompt text (Requirement 6.3).
		for i := range rows {
			rows[i] = render.Dim(rows[i])
		}
	}
	return rows
}

// chipKind is the hit kind of a Composer chip.
func chipKind(k string) int {
	switch k {
	case "agent":
		return hitAgent
	case "model":
		return hitModel
	}
	return hitAttach
}

// wordBellu and wordCode are the pixel wordmark, three rows of block letters.
var (
	wordBellu = []string{
		"█▀▀▄ █▀▀█ █ █ █  █",
		"█▀▀▄ █▀▀▀ █ █ █  █",
		"▀▀▀▀ ▀▀▀▀ ▀ ▀ ▀▀▀▀",
	}
	wordCode = []string{
		"█▀▀▀ █▀▀█ ▄▄▄█ █▀▀█",
		"█    █  █ █  █ █▀▀▀",
		"▀▀▀▀ ▀▀▀▀ ▀▀▀▀ ▀▀▀▀",
	}
)

// wordmarkW is the width of the logo: the icon tile, two spaces and the
// pixel wordmark.
var wordmarkW = render.Width(wordBellu[0]) + 2 + render.Width(wordCode[0])

// The big logo is the wordmark "bellu code" in a lowercase pixel font drawn
// with half blocks, so one pixel is half a cell tall and the strokes look
// even: "bellu" in the weak text, "code" in the primary color.

// dotPx is the height of a letter in pixels; two pixels make one row.
const (
	dotPx   = 8
	dotRows = dotPx / 2
)

// dotGlyphs are the letters, dotPx pixel rows each; '#' is a lit pixel.
var dotGlyphs = map[rune][]string{
	'b': {"#....", "#....", "#####", "#...#", "#...#", "#...#", "#...#", "#####"},
	'e': {".....", ".....", "#####", "#...#", "#####", "#....", "#....", "#####"},
	'l': {"#", "#", "#", "#", "#", "#", "#", "#"},
	'u': {".....", ".....", "#...#", "#...#", "#...#", "#...#", "#...#", "#####"},
	'c': {".....", ".....", "#####", "#....", "#....", "#....", "#....", "#####"},
	'o': {".....", ".....", "#####", "#...#", "#...#", "#...#", "#...#", "#####"},
	'd': {"....#", "....#", "#####", "#...#", "#...#", "#...#", "#...#", "#####"},
}

// dotWord is the pixel rows of a word, one column between letters.
func dotWord(word string) []string {
	rows := make([]string, dotPx)
	for i, r := range word {
		g := dotGlyphs[r]
		for y := 0; y < dotPx; y++ {
			if i > 0 {
				rows[y] += "."
			}
			rows[y] += g[y]
		}
	}
	return rows
}

// dotRow draws two pixel rows as one row of half blocks in one color.
func dotRow(top, bottom string, color func(string) string) string {
	var b strings.Builder
	run := ""
	flush := func() {
		if run != "" {
			b.WriteString(color(run))
			run = ""
		}
	}
	for i := 0; i < len(top); i++ {
		t, u := top[i] == '#', bottom[i] == '#'
		switch {
		case t && u:
			run += "█"
		case t:
			run += "▀"
		case u:
			run += "▄"
		default:
			flush()
			b.WriteString(" ")
		}
	}
	flush()
	return b.String()
}

// dotLogoW is the width of the big logo: "bellu", three cells, "code".
var dotLogoW = len(dotWord("bellu")[0]) + 3 + len(dotWord("code")[0])

// dotLogo draws the big logo.
func dotLogo(env app.Env, nc bool) []string {
	weak := func(s string) string { return paint(env, nc, "text-weak", s) }
	brand := func(s string) string { return paint(env, nc, "primary", s) }
	bellu, code := dotWord("bellu"), dotWord("code")
	out := make([]string, dotRows)
	for y := range out {
		out[y] = dotRow(bellu[2*y], bellu[2*y+1], weak) + "   " + dotRow(code[2*y], code[2*y+1], brand)
	}
	return out
}

// Texts of the Bellu Intel banner, as on the Web_App.
const (
	IntelLead = "Running a basic OSV scan."
	IntelNote = "Switch to the Bellu Intel security knowledge graph for exploited CVEs, risk ranking and fixes."
	// IntelHostedNote is the note while a knowledge graph is the source.
	IntelHostedNote = "Scans use the security knowledge graph for exploited CVEs, risk ranking and fixes."
)

// Labels of the actions of the Bellu Intel strip, as on the Web_App.
const (
	IntelSignIn   = "Sign in"
	IntelOwnGraph = "Host your own graph"
)

// intelButton is where one action of the strip sits: the row in the strip
// and the cells from the left edge of the strip.
type intelButton struct {
	row, x0, x1 int
	kind        int
}

// intelBanner is the gray strip under the Composer while the scans use the
// basic source, as on the Web_App new session page: the Bellu mark, the lead
// and the note, and the Sign in and Host your own graph actions. On a wide
// strip the actions sit right of the lead; else on their own row.
// intelAction is one action of the strip: a key cap (outlined button) or
// bold text (ghost button), as on the Web_App.
type intelAction struct {
	label string
	kind  int
	cap   bool
}

// intelStrip is the content of the strip for the vulnerability source in use:
// the basic OSV source offers Sign in; Bellu Intel and an own graph say what
// is in use.
func (v *View) intelStrip() (lead, note string, acts []intelAction, ok bool) {
	switch v.setup.vuln {
	case "basic":
		return IntelLead, IntelNote, []intelAction{{IntelSignIn, hitIntel, true}, {IntelOwnGraph, hitOwnGraph, false}}, true
	case "hosted":
		lead = "Bellu Intel is connected."
		if v.setup.intelEmail != "" {
			lead = "Connected to Bellu Intel as " + v.setup.intelEmail + "."
		}
		return lead, IntelHostedNote, []intelAction{{IntelOwnGraph, hitOwnGraph, false}}, true
	case "own":
		return "Using your own security knowledge graph.", IntelHostedNote, []intelAction{{"Settings", hitOwnGraph, true}}, true
	}
	return "", "", nil, false
}

func intelBanner(env app.Env, nc bool, w int, leadText, note string, actions []intelAction) ([]string, []intelButton) {
	prof := homeProfile(env, nc)
	bg := render.TokenBGSGR(prof, "surface-raised-base")
	strong := func(s string) string { return paint(env, nc, "text-strong", s) }
	weak := func(s string) string { return paint(env, nc, "text-weak", s) }
	inner := w - 4
	var acts string
	actsW := 0
	type span struct{ x0, x1, kind int }
	var spans []span
	for i, a := range actions {
		if i > 0 {
			acts += "  "
			actsW += 2
		}
		aw := render.Width(a.label)
		if a.cap {
			acts += composerui.KeyCap(prof, a.label)
			aw = composerui.KeyCapWidth(prof, a.label)
		} else {
			acts += render.Bold + strong(a.label) + render.Reset
		}
		spans = append(spans, span{actsW, actsW + aw, a.kind})
		actsW += aw
	}
	mark := paint(env, nc, "primary", "◆") + " "
	lead := render.Truncate(leadText, inner-2)
	type row struct {
		text string
		w    int
	}
	var rows []row
	var btns []intelButton
	button := func(r, x int) {
		for _, sp := range spans {
			btns = append(btns, intelButton{row: r, x0: x + sp.x0, x1: x + sp.x1, kind: sp.kind})
		}
	}
	side := 2+render.Width(lead)+3+actsW <= inner
	if side {
		gap := inner - 2 - render.Width(lead) - actsW
		rows = append(rows, row{mark + render.Bold + strong(lead) + render.Reset + strings.Repeat(" ", gap) + acts, inner})
		button(0, 2+inner-actsW)
	} else {
		rows = append(rows, row{mark + render.Bold + strong(lead) + render.Reset, 2 + render.Width(lead)})
	}
	for _, l := range wrapWords(note, inner-2, 2) {
		rows = append(rows, row{"  " + weak(l), 2 + render.Width(l)})
	}
	if !side {
		button(len(rows), 2+2)
		rows = append(rows, row{"  " + acts, 2 + actsW})
	}
	if bg == "" || nc {
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = "  " + r.text
		}
		return out, btns
	}
	fg := render.BGToFG(bg)
	out := []string{fg + strings.Repeat("▄", w) + render.Reset}
	for _, r := range rows {
		body := "  " + r.text + strings.Repeat(" ", max(inner-r.w, 0)) + "  "
		out = append(out, bg+strings.ReplaceAll(body, render.Reset, render.Reset+bg)+render.Reset)
	}
	for i := range btns {
		btns[i].row++ // the top edge
	}
	return append(out, fg+strings.Repeat("▀", w)+render.Reset), btns
}

// wrapWords breaks text at spaces into at most n lines of w cells; the last
// line is cut with an ellipsis when the text does not fit.
func wrapWords(text string, w, n int) []string {
	var out []string
	cur := ""
	words := strings.Fields(text)
	for i, word := range words {
		next := word
		if cur != "" {
			next = cur + " " + word
		}
		if render.Width(next) <= w || cur == "" {
			cur = next
			continue
		}
		if len(out) == n-1 {
			cur = render.Truncate(cur+" "+strings.Join(words[i:], " "), w)
			break
		}
		out, cur = append(out, cur), word
	}
	if cur != "" {
		out = append(out, render.Truncate(cur, w))
	}
	return out
}
