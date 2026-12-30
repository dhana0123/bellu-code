package tools

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Registry maps the 19 tool names the Web_App registers to their renderers.
var Registry = map[string]Renderer{
	"read": Read, "write": Edit, "edit": Edit, "patch": Edit,
	"shell": Shell, "subagent": Subagent, "task": Subagent,
	"artifact": Artifact, "codemode": Codemode,
	"list": List, "glob": List, "grep": List,
	"webfetch": Fetch, "websearch": Fetch,
	"worktree": ActionResult, "schedule": ActionResult,
	"skill": Skill, "question": Question, "todo": Todo,
}

// RendererFor returns the registered renderer of a tool name, or Generic.
func RendererFor(tool string) Renderer {
	if r, ok := Registry[tool]; ok {
		return r
	}
	return Generic
}

// Render renders one tool call. A failed call always shows the error card with
// its input kept; other statuses use the registered renderer. Every line fits
// ctx.Width.
func Render(v ToolView, ctx RenderCtx) []string {
	var lines []string
	if v.Status == "error" {
		lines = ErrorCard(v, ctx)
	} else {
		lines = RendererFor(v.Tool)(v, ctx)
	}
	return fit(lines, ctx.width())
}

func fit(lines []string, width int) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, render.Truncate(l, width))
	}
	return out
}

// Header is the first line of a tool row: a spinner and the running label
// while the call is pending or running, else the icon and label. A running row
// that waits for a permission shows `?` in the `warning` token instead of the
// spinner.
func Header(v ToolView, ctx RenderCtx) string {
	l := LabelFor(v)
	if IsActive(v.Status) {
		if PermissionPending(v.PartID) {
			// A pending permission request marks the row (Requirement 22.37).
			return paintToken(ctx.Profile, "warning", "? "+l.Running)
		}
		return render.SpinnerFrame(ctx.Elapsed) + " " + l.Running
	}
	return l.Icon + " " + l.Text
}

func indent(lines []string, n int) []string {
	pad := strings.Repeat(" ", n)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = pad + l
	}
	return out
}

func splitLines(s string) []string {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// withOutput is the header, plus the output when the row is expanded.
func withOutput(v ToolView, ctx RenderCtx) []string {
	lines := []string{Header(v, ctx)}
	if ctx.Expanded && v.Output != "" {
		lines = append(lines, indent(splitLines(stripANSI(v.Output)), 2)...)
	}
	return lines
}

// ErrorCard is the card of a failed call: the label and message in the error
// token, then the tool input, which stays visible.
func ErrorCard(v ToolView, ctx RenderCtx) []string {
	p := ctx.Profile
	msg := strings.TrimSpace(v.Error)
	if msg == "" {
		msg = "tool failed"
	}
	lines := []string{paintErr(p, "✗ "+LabelFor(v).Text)}
	if !ctx.Expanded {
		// As on the Web_App, the error text shows once the row is opened.
		return lines
	}
	for _, l := range splitLines(msg) {
		lines = append(lines, "  "+paintErr(p, l))
	}
	for _, l := range inputLines(v) {
		lines = append(lines, "  "+l)
	}
	return lines
}

func paintErr(p theme.Profile, s string) string {
	if p.Theme == nil && !p.NoColor {
		return s
	}
	if p.NoColor {
		// The ✗ marker already distinguishes the error; adding the role
		// symbol would double it, so NO_COLOR uses the bold attribute only.
		attrs, _ := theme.Attrs(theme.RoleError)
		codes := make([]string, len(attrs))
		for i, a := range attrs {
			codes[i] = strconv.Itoa(a)
		}
		return "\x1b[" + strings.Join(codes, ";") + "m" + s + "\x1b[0m"
	}
	return p.Paint(theme.RoleError, s)
}

// inputLines shows the call input, one key per line, so it stays readable on
// an error card.
func inputLines(v ToolView) []string {
	if len(v.Input) == 0 {
		if s := strings.TrimSpace(v.RawInput); s != "" {
			return []string{"input: " + clip(strings.Join(strings.Fields(s), " "), MaxSummary)}
		}
		return nil
	}
	s := orderedSummary(v)
	if s == "" {
		return []string{"input: " + clip(strings.Join(strings.Fields(v.RawInput), " "), MaxSummary)}
	}
	return []string{"input: " + clip(s, MaxSummary)}
}

// Generic shows the tool name and an input summary of at most MaxSummary
// characters, as one line like the closed card of the Web_App. Expanded it
// shows the input and the output.
func Generic(v ToolView, ctx RenderCtx) []string {
	if IsActive(v.Status) {
		return []string{Header(v, ctx)}
	}
	lines := []string{"✓ " + v.Tool}
	if s := InputSummary(v); s != "" {
		lines[0] += " " + s
	}
	if !ctx.Expanded {
		return lines
	}
	if in := inputLines(v); len(in) > 0 {
		lines = append(lines, "  "+paintToken(ctx.Profile, "text-weak", "input"))
		lines = append(lines, indent(in, 4)...)
	}
	if out := splitLines(stripANSI(v.Output)); len(out) > 0 {
		lines = append(lines, "  "+paintToken(ctx.Profile, "text-weak", "output"))
		lines = append(lines, indent(out, 4)...)
	}
	return lines
}

// Read renders read.
func Read(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// Fetch renders webfetch and websearch.
func Fetch(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// Skill renders skill.
func Skill(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// Question renders question.
func Question(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// Artifact renders artifact.
func Artifact(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// Codemode renders codemode.
func Codemode(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// List renders list, glob and grep: the label with its match count, and the
// result lines when expanded.
func List(v ToolView, ctx RenderCtx) []string { return withOutput(v, ctx) }

// ActionResult renders worktree and schedule: the action and the first line of
// the result. Without an action it falls back to Generic.
func ActionResult(v ToolView, ctx RenderCtx) []string {
	action := str(v.Input["action"])
	if action == "" || IsActive(v.Status) {
		return Generic(v, ctx)
	}
	line := "✓ " + v.Tool + " " + action
	if first := strings.TrimSpace(firstLine(v.Output)); first != "" {
		line += " — " + first
	}
	return []string{line}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Todo renders todo. A completed call with items shows "# Todos" and one row
// per item with a status marker; other states show the inline label.
func Todo(v ToolView, ctx RenderCtx) []string {
	items := todoItems(v)
	if v.Status != "completed" || len(items) == 0 {
		return []string{Header(v, ctx)}
	}
	lines := []string{"# Todos"}
	for _, it := range items {
		lines = append(lines, paintTodo(ctx.Profile, it))
	}
	return lines
}

// paintTodo is one todo row: the in-progress row is in the `warning` token,
// the other rows in `text-weak`, and the text of a cancelled row is struck
// through (Requirement 21.87). Without a theme the row has no color but the
// strike-through stays.
func paintTodo(p theme.Profile, it todoItem) string {
	marker := "  " + TodoMarker(it.status) + " "
	text := it.content
	if it.status == "cancelled" {
		text = "\x1b[9m" + text + "\x1b[29m"
	}
	tok := theme.Token("text-weak")
	if it.status == "in_progress" {
		tok = "warning"
	}
	fg := tokenSGR(p, tok)
	if fg == "" {
		return marker + text
	}
	return "\x1b[" + fg + "m" + marker + text + "\x1b[0m"
}

// tokenSGR is the foreground SGR parameter of a theme token, "" when the
// profile has no color.
func tokenSGR(p theme.Profile, tok theme.Token) string {
	if p.NoColor || p.Theme == nil {
		return ""
	}
	d := p.Depth
	if !d.Valid() {
		d = theme.Truecolor
	}
	c, err := p.Theme.Color(p.Mode, tok)
	if err != nil {
		return ""
	}
	q, idx := theme.Quantize(c, d)
	switch d {
	case theme.Color256:
		return "38;5;" + strconv.Itoa(idx)
	case theme.Color16:
		if idx < 8 {
			return strconv.Itoa(30 + idx)
		}
		return strconv.Itoa(90 + idx - 8)
	}
	return fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B)
}

type todoItem struct{ content, status string }

func todoItems(v ToolView) []todoItem {
	raw, ok := v.Metadata["todos"].([]any)
	if !ok {
		raw, ok = v.Input["todos"].([]any)
	}
	if !ok {
		return nil
	}
	var out []todoItem
	for _, e := range raw {
		o, ok := e.(map[string]any)
		if !ok {
			return nil
		}
		c, ok1 := o["content"].(string)
		s, ok2 := o["status"].(string)
		if !ok1 || !ok2 {
			return nil
		}
		out = append(out, todoItem{c, s})
	}
	return out
}

// Shell limits.
const (
	DefaultShellLimit = 10
	MaxShellLimit     = 1000
)

// ClampShellLimit maps a configured limit into 1..1000; 0 gives the default.
func ClampShellLimit(n int) int {
	switch {
	case n == 0:
		return DefaultShellLimit
	case n < 1:
		return 1
	case n > MaxShellLimit:
		return MaxShellLimit
	}
	return n
}

// ShellHidden is the number of output lines hidden by the limit in the
// collapsed view.
func ShellHidden(output string, limit int) int {
	n := len(splitLines(stripANSI(output)))
	if h := n - ClampShellLimit(limit); h > 0 {
		return h
	}
	return 0
}

// ShellCommandLine is the command as the Web_App shows it: `cd <dir> && `
// before the command unless the directory is the current one.
func ShellCommandLine(v ToolView) string {
	cmd := str(v.Input["command"])
	dir := firstNonEmpty(str(v.Input["workdir"]), str(v.Input["cwd"]))
	if dir != "" && dir != "." && cmd != "" {
		return "cd " + dir + " && " + cmd
	}
	return cmd
}

// Shell renders shell as on the Web_App: the header `$ <command>`, a spinner
// and the command while it runs. The output shows while the command runs or
// failed, or when the row is opened; it is cut to its last lines with the
// count of the earlier ones unless the row is opened.
func Shell(v ToolView, ctx RenderCtx) []string {
	line := ShellCommandLine(v)
	failed := v.Status == "error"
	var head string
	switch {
	case IsActive(v.Status) && PermissionPending(v.PartID):
		head = paintToken(ctx.Profile, "warning", "? "+line)
	case IsActive(v.Status) && line == "":
		head = render.SpinnerFrame(ctx.Elapsed) + " Writing command…"
	case IsActive(v.Status):
		head = Header(v, ctx) + " " + line
	case failed:
		head = paintErr(ctx.Profile, "$ "+line)
	default:
		head = "$ " + line
	}
	if v.Status == "completed" && str(v.Metadata["status"]) == "running" {
		head += "  " + paintToken(ctx.Profile, "text-weak", "Background")
	}
	lines := []string{head}
	if !(IsActive(v.Status) || failed || ctx.Expanded) {
		return lines
	}
	lines = append(lines, tail(v, ctx)...)
	if failed {
		lines = append(lines, "  "+paintErr(ctx.Profile, "Command failed"))
	}
	return lines
}

func exitCode(meta Rec) (int, bool) {
	for _, k := range []string{"exit", "exitCode", "exit_code"} {
		if f, ok := num(meta[k]); ok {
			return int(f), true
		}
	}
	return 0, false
}

func tail(v ToolView, ctx RenderCtx) []string {
	out := splitLines(strings.TrimSpace(stripANSI(v.Output)))
	limit := ClampShellLimit(ctx.ShellLimit)
	weak := func(s string) string { return paintToken(ctx.Profile, "text-weak", s) }
	if ctx.Expanded || len(out) <= limit {
		return indent(paintAll(out, weak), 2)
	}
	hidden := len(out) - limit
	lines := []string{"  " + weak(fmt.Sprintf("(%d earlier %s)", hidden, plural(hidden, "line", "lines")))}
	return append(lines, indent(paintAll(out[hidden:], weak), 2)...)
}

func paintAll(ls []string, f func(string) string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = f(l)
	}
	return out
}

// Edit renders write, edit and patch: a header and the diff of the change in
// the layout RenderDiff picks for the width.
func Edit(v ToolView, ctx RenderCtx) []string {
	if IsActive(v.Status) {
		return []string{Header(v, ctx)}
	}
	path := pathOf(v.Input)
	var head string
	switch Canonical(v.Tool) {
	case "write":
		head = "# Wrote " + path
	case "patch":
		head = "← Patched " + path
		if path == "" {
			head = "← Patched"
		}
	default:
		head = "← Edit " + path
	}
	d := DiffText(v)
	if add, del := diffCounts(d); add+del > 0 {
		head += "  " + paintToken(ctx.Profile, "success", fmt.Sprintf("+%d", add)) + " " + paintErr(ctx.Profile, fmt.Sprintf("-%d", del))
	}
	lines := []string{head}
	// As on the Web_App the diff card is closed until the row is opened.
	if ctx.Expanded && d != "" {
		lines = append(lines, timeline.RenderDiffWrap(d, ctx.width(), ctx.DiffWrap, ctx.Profile)...)
	}
	return lines
}

// diffCounts is the number of added and removed lines of a unified diff.
func diffCounts(d string) (add, del int) {
	for _, l := range strings.Split(d, "\n") {
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
		case strings.HasPrefix(l, "+"):
			add++
		case strings.HasPrefix(l, "-"):
			del++
		}
	}
	return add, del
}

// DiffText is the unified diff of an edit, write or patch call: the Core's
// metadata diff when present, else one built from the input.
func DiffText(v ToolView) string {
	if d := str(v.Metadata["diff"]); d != "" {
		return d
	}
	switch Canonical(v.Tool) {
	case "patch":
		return str(v.Input["patchText"])
	case "write":
		c, ok := v.Input["content"].(string)
		if !ok || c == "" {
			return ""
		}
		return unified(nil, splitLines(c))
	default:
		o, ok1 := v.Input["oldString"].(string)
		n, ok2 := v.Input["newString"].(string)
		if !ok1 || !ok2 {
			return ""
		}
		return unified(splitLines(o), splitLines(n))
	}
}

func unified(old, new []string) string {
	var b strings.Builder
	start := func(n int) int {
		if n == 0 {
			return 0
		}
		return 1
	}
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", start(len(old)), len(old), start(len(new)), len(new))
	for _, l := range old {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range new {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

// Subagent renders subagent and task: the label with agent, description,
// model and cost, the status, and the child-session action.
func Subagent(v ToolView, ctx RenderCtx) []string {
	line := Header(v, ctx)
	if v.ChildSession != "" {
		line += "  " + paintToken(ctx.Profile, "text-weak", "Open session ↗")
	}
	return []string{line}
}

func subagentStatus(s string) string {
	switch s {
	case "pending", "running", "completed", "error":
		return s
	}
	return "pending"
}

// ActionKind names what the UI must do after a row is activated.
type ActionKind int

// Action kinds.
const (
	ActionNone ActionKind = iota
	// ActionOpenSession opens the session in Action.SessionID.
	ActionOpenSession
	// ActionNotice shows Action.Notice and keeps the current view.
	ActionNotice
)

// NoChildNotice is shown when a subagent row without a child session is
// activated.
const NoChildNotice = "No child session exists for this subagent."

// Action is the result of activating a row. The renderer never opens views.
type Action struct {
	Kind      ActionKind
	SessionID string
	Notice    string
}

// Activate returns the action for activating a tool row. Only subagent rows
// act: they open the child session, or give a notice when there is none.
func Activate(v ToolView) Action {
	if Canonical(v.Tool) != "subagent" {
		return Action{}
	}
	if v.ChildSession == "" {
		return Action{Kind: ActionNotice, Notice: NoChildNotice}
	}
	return Action{Kind: ActionOpenSession, SessionID: v.ChildSession}
}

// ---- code-mode dialog, tool image dialog and their entry points (22.28, 22.39) ----

// KindToolImage is the dialog kind of the image Dialog opened from a preview of
// a tool row. Args: session_id, message_id, part_id, index.
const KindToolImage store.DialogKind = "tool_image"

// CodemodeDialog returns the code-mode Dialog of a codemode tool part. ok is
// false for any other part.
func CodemodeDialog(p wire.Part) (store.DialogState, bool) {
	v, ok := ViewOf(p)
	if !ok || Canonical(v.Tool) != "codemode" {
		return store.DialogState{}, false
	}
	out, failed := v.Output, "0"
	if v.Status == "error" {
		failed = "1"
		if v.Error != "" {
			out = v.Error
		}
	}
	dur := ""
	if p.TimeUpdated > p.TimeCreated && p.TimeCreated > 0 {
		dur = strconv.FormatInt(p.TimeUpdated-p.TimeCreated, 10)
	}
	return store.DialogState{Kind: dialogs.KindCodeMode, Args: map[string]string{
		"code": str(v.Input["code"]), "output": out, "failed": failed, "status": v.Status, "duration_ms": dur,
	}}, true
}

// lastCodemode returns the newest codemode part of a session.
func lastCodemode(ss *store.SessionState) (wire.Part, bool) {
	if ss == nil {
		return wire.Part{}, false
	}
	ms := ss.OrderedMessages()
	for i := len(ms) - 1; i >= 0; i-- {
		for j := len(ms[i].Parts) - 1; j >= 0; j-- {
			p := ms[i].Parts[j].Part
			if p.Type == wire.PartTool {
				if _, ok := CodemodeDialog(p); ok {
					return p, true
				}
			}
		}
	}
	return wire.Part{}, false
}

// findPart returns the tool part of a session whose id hash is h and that fits
// the predicate.
func findPart(ss *store.SessionState, h uint16, ok func(wire.Part) bool) (wire.Part, bool) {
	if ss == nil {
		return wire.Part{}, false
	}
	for _, m := range ss.OrderedMessages() {
		for _, ps := range m.Parts {
			if ps.Part.Type == wire.PartTool && PartHash(ps.Part.ID) == h && ok(ps.Part) {
				return ps.Part, true
			}
		}
	}
	return wire.Part{}, false
}

// toolClick opens the code-mode Dialog for a click on the header of a codemode
// row and the image Dialog for a click on a preview. It finds them through the
// invisible markers of the last frame.
func toolClick(m *app.Model, env app.Env, _ app.Layout, ev dialogs.Mouse) (app.Outcome, bool) {
	if ev.Wheel != 0 || env.State.Route.Kind != store.RouteSession || ev.X < 0 || ev.Y < 0 {
		return app.Outcome{}, false
	}
	lines := strings.Split(m.Frame(), "\n")
	if ev.Y >= len(lines) || !strings.Contains(lines[ev.Y], "\x1b[58;2;") {
		return app.Outcome{}, false
	}
	mk, ok := ClickedMark(lines[ev.Y], ev.X)
	if !ok {
		return app.Outcome{}, false
	}
	sid := env.State.Route.SessionID
	ss := env.State.Sessions[sid]
	switch mk.Kind {
	case MarkHeader:
		p, ok := findPart(ss, mk.Hash, func(p wire.Part) bool { _, ok := CodemodeDialog(p); return ok })
		if !ok {
			return app.Outcome{}, false
		}
		d, _ := CodemodeDialog(p)
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: d}}}, true
	case MarkImage:
		p, ok := findPart(ss, mk.Hash, func(p wire.Part) bool { return len(ToolImages(p)) > mk.N })
		if !ok {
			return app.Outcome{}, false
		}
		d := store.DialogState{Kind: KindToolImage, Args: map[string]string{
			"session_id": sid, "message_id": p.MessageID, "part_id": p.ID, "index": strconv.Itoa(mk.N)}}
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: d}}}, true
	}
	return app.Outcome{}, false
}

func showScriptDetails(_ *app.Model, env app.Env, _ keys.Action) app.Outcome {
	if p, ok := lastCodemode(env.State.Sessions[env.State.Route.SessionID]); ok {
		d, _ := CodemodeDialog(p)
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: d}}}
	}
	return app.Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: "No code-mode call in this session", At: env.Now.UnixMilli()}}}
}

func toolImageDialog(env dialogs.Env, d store.DialogState) *dialogs.Entry {
	ss := env.State.Sessions[d.Args["session_id"]]
	if ss == nil {
		return nil
	}
	var part wire.Part
	if ms := ss.Messages[d.Args["message_id"]]; ms != nil {
		for _, ps := range ms.Parts {
			if ps.Part.ID == d.Args["part_id"] {
				part = ps.Part
			}
		}
	}
	imgs := ToolImages(part)
	if len(imgs) == 0 {
		return nil
	}
	items := make([]dialogs.ImageItem, len(imgs))
	for i, im := range imgs {
		items[i] = dialogs.ImageItem{Name: im.Name, Mime: im.Mime, Data: im.Data, Partial: len(im.Data) == 0}
	}
	dlg := dialogs.NewImagePreview(d.Args["session_id"], items, os.Getenv("NO_COLOR") != "")
	n, _ := strconv.Atoi(d.Args["index"])
	if c, err := keys.ParseChord("right"); err == nil {
		for i := 0; i < n && i < len(items)-1; i++ {
			dlg.Key(dialogs.Key{Chord: c})
		}
	}
	return &dialogs.Entry{Dialog: dlg}
}

func init() {
	app.AddHitRegion("tool_rows_click", 0, toolClick)
	app.RegisterHandlers(map[keys.Action]app.Handler{keys.ActShowScriptDetails: showScriptDetails})
	dialogs.Register(KindToolImage, toolImageDialog)
}
