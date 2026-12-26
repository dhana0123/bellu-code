package session

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// AnswerRequired is shown when a question is submitted with no answer (Requirement 8.9).
const AnswerRequired = "An answer is required: choose an option or type one."

var permissionChoices = []struct{ label, reply string }{
	{"Allow once", wire.ReplyAllowOnce},
	{"Allow always", wire.ReplyAllowAlways},
	{"Deny", wire.ReplyReject},
}

// promptUI is the interaction state of the prompt shown now. It resets when
// the request shown changes.
type promptUI struct {
	id      string
	cursor  int
	picked  map[int]bool
	item    int
	answers [][]string
	text    []rune
	err     string
}

// activePrompt is the prompt shown for the open session: a permission request
// first, else a question, each in arrival order.
type activePrompt struct {
	perm *wire.PermissionRequest
	q    *wire.QuestionRequest
}

func (v *View) active(st store.State, id string) activePrompt {
	var a activePrompt
	for i := range st.Prompts.Permissions {
		if st.Prompts.Permissions[i].SessionID == id {
			a.perm = &st.Prompts.Permissions[i]
			break
		}
	}
	for i := range st.Prompts.Questions {
		if st.Prompts.Questions[i].SessionID == id {
			a.q = &st.Prompts.Questions[i]
			break
		}
	}
	if a.perm != nil {
		a.q = nil
	}
	cur := ""
	switch {
	case a.perm != nil:
		cur = "p:" + a.perm.ID
	case a.q != nil:
		cur = "q:" + a.q.ID
	}
	if cur != v.prompt.id {
		v.permFull = false // a new prompt, or none, ends the fullscreen view
		v.prompt = promptUI{id: cur}
	}
	return a
}

func (a activePrompt) any() bool { return a.perm != nil || a.q != nil }

// promptDock draws the inline prompt above the composer.
func (v *View) promptDock(env app.Env, id string, w int) []string {
	a := v.active(env.State, id)
	var out []string
	switch {
	case a.perm != nil:
		out = v.permissionLines(env, id, *a.perm, w)
	case a.q != nil:
		out = v.questionLines(*a.q, w)
	}
	if len(out) > maxDockLines {
		out = append(out[:maxDockLines-1], "…")
	}
	return clip(out, w)
}

func sessionTitle(st store.State, id string) string {
	if ss := st.Sessions[id]; ss != nil && strings.TrimSpace(ss.Meta.Title) != "" {
		return ss.Meta.Title
	}
	return id
}

func (v *View) permissionLines(env app.Env, id string, p wire.PermissionRequest, w int) []string {
	return v.permissionLinesN(env, id, p, w, maxDiffLines)
}

// permissionFullscreen draws the permission prompt, with its whole diff or
// command, over the full area. The choices stay at the bottom.
func (v *View) permissionFullscreen(env app.Env, id string, p wire.PermissionRequest, w, h int) []string {
	lines := v.permissionLinesN(env, id, p, w, -1)
	// Wrap the command or target, which the inline prompt truncates.
	if len(lines) > 1 {
		head := lines[:1]
		for _, l := range render.Wrap(strings.TrimLeft(lines[1], " "), max(w-2, 1)) {
			head = append(head, "  "+l)
		}
		lines = append(head, lines[2:]...)
	}
	tail := len(permissionChoices) + 1
	if len(lines) > h && h > tail+1 {
		body := lines[:len(lines)-tail]
		lines = append(append([]string(nil), body[:h-tail-1]...), "…")
		lines = append(lines, permissionTail(v, env, p)...)
	}
	if k := env.Keys.Display(keys.ActPermFullscreen); k != "" && len(lines) > 0 {
		lines[len(lines)-1] = "  " + k + " back · up/down choose · enter confirm · y once · a always · d deny"
	}
	if len(lines) > h {
		lines = lines[len(lines)-h:]
	}
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = render.Truncate(lines[i], w)
		}
	}
	return out
}

// permissionTail is the choice list and hint of a permission prompt.
func permissionTail(v *View, env app.Env, p wire.PermissionRequest) []string {
	var out []string
	for i, c := range permissionChoices {
		mark := "  "
		if i == v.prompt.cursor {
			mark = "▸ "
		}
		out = append(out, mark+itoa(i+1)+" "+c.label)
	}
	return append(out, "  up/down choose · enter confirm · y once · a always · d deny")
}

// permissionLinesN draws the prompt with at most diffMax diff lines; a
// negative diffMax keeps every line.
func (v *View) permissionLinesN(env app.Env, id string, p wire.PermissionRequest, w, diffMax int) []string {
	out := []string{
		"─ Permission required · " + sessionTitle(env.State, id),
		"  " + p.Tool + " " + p.Target,
	}
	if d := v.editDiff(env, id, p); d != "" {
		lines := timeline.RenderDiffWrap(d, max(w-2, 1), env.State.Prefs.Bool("diff_wrap"), v.profile(env))
		if diffMax >= 0 && len(lines) > diffMax {
			lines = append(lines[:diffMax], "…")
		}
		for _, l := range lines {
			out = append(out, "  "+l)
		}
	}
	for i, c := range permissionChoices {
		mark := "  "
		if i == v.prompt.cursor {
			mark = "▸ "
		}
		out = append(out, mark+itoa(i+1)+" "+c.label)
	}
	out = append(out, "  up/down choose · enter confirm · y once · a always · d deny")
	return out
}

// editDiff finds the diff of the file edit a permission request is about: the
// pending or running edit, write or patch tool part of the session.
func (v *View) editDiff(env app.Env, id string, p wire.PermissionRequest) string {
	switch tools.Canonical(p.Tool) {
	case "edit", "write", "patch":
	default:
		return ""
	}
	ss := env.State.Sessions[id]
	if ss == nil {
		return ""
	}
	msgs := ss.OrderedMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		for j := len(msgs[i].Parts) - 1; j >= 0; j-- {
			part := msgs[i].Parts[j].Part
			tv, ok := tools.ViewOf(part)
			if !ok || tools.Canonical(tv.Tool) != tools.Canonical(p.Tool) {
				continue
			}
			if tools.IsActive(tv.Status) {
				if d := tools.DiffText(tv); d != "" {
					return d
				}
			}
		}
	}
	return ""
}

func (v *View) questionLines(q wire.QuestionRequest, w int) []string {
	if len(q.Items) == 0 {
		return nil
	}
	i := min(v.prompt.item, len(q.Items)-1)
	it := q.Items[i]
	head := "─ Question"
	if len(q.Items) > 1 {
		head += " " + itoa(i+1) + "/" + itoa(len(q.Items))
	}
	if it.Header != "" {
		head += " · " + it.Header
	}
	out := []string{head}
	for _, l := range render.Wrap(it.Text, max(w-2, 1)) {
		out = append(out, "  "+l)
	}
	for k, o := range it.Options {
		mark := "  "
		if k == v.prompt.cursor {
			mark = "▸ "
		}
		box := ""
		if it.Multiple {
			box = "[ ] "
			if v.prompt.picked[k] {
				box = "[x] "
			}
		}
		line := mark + box + o.Label
		if o.Description != "" {
			line += " — " + o.Description
		}
		out = append(out, line)
	}
	mark := "  "
	if v.prompt.cursor == len(it.Options) {
		mark = "▸ "
	}
	out = append(out, mark+"Type your own answer: "+string(v.prompt.text))
	if v.prompt.err != "" {
		out = append(out, "  "+v.profile(app.Env{}).Paint(theme.RoleError, v.prompt.err))
	}
	hint := "  up/down move · enter answer · esc dismiss"
	if it.Multiple {
		hint = "  up/down move · space toggle · enter answer · esc dismiss"
	}
	return append(out, hint)
}

// promptAction handles a shortcut action while a prompt is shown. handled is
// false when the action is not a prompt action.
func (v *View) promptAction(env app.Env, id string, a activePrompt, act string) (app.Outcome, bool) {
	switch act {
	case "up", "down":
		n := 1
		if a.perm != nil {
			n = len(permissionChoices)
		} else {
			it := a.q.Items[min(v.prompt.item, len(a.q.Items)-1)]
			n = len(it.Options) + 1
		}
		if act == "up" {
			v.prompt.cursor = (v.prompt.cursor + n - 1) % n
		} else {
			v.prompt.cursor = (v.prompt.cursor + 1) % n
		}
		return app.Outcome{}, true
	case "enter":
		if a.perm != nil {
			return v.replyPermission(id, *a.perm, permissionChoices[v.prompt.cursor].reply), true
		}
		return v.submitAnswer(env, id, *a.q), true
	case "esc":
		if a.q != nil {
			return app.Outcome{Effects: []store.Effect{store.NewEffect(app.EffQuestionDismiss, "session_id", id, "id", a.q.ID)}}, true
		}
	}
	return app.Outcome{}, false
}

func (v *View) replyPermission(id string, p wire.PermissionRequest, reply string) app.Outcome {
	return app.Outcome{Effects: []store.Effect{store.NewEffect(store.EffReplyPermission,
		"session_id", id, "id", p.ID, "reply", reply)}}
}

// submitAnswer validates the answer of the current item. The next item is shown
// after it; the last one sends all answers.
func (v *View) submitAnswer(env app.Env, id string, q wire.QuestionRequest) app.Outcome {
	i := min(v.prompt.item, len(q.Items)-1)
	it := q.Items[i]
	var sel []string
	if it.Multiple {
		for k, o := range it.Options {
			if v.prompt.picked[k] {
				sel = append(sel, o.Label)
			}
		}
	} else if v.prompt.cursor < len(it.Options) {
		sel = []string{it.Options[v.prompt.cursor].Label}
	}
	text := strings.TrimSpace(string(v.prompt.text))
	if err := store.ValidateAnswer(sel, text); err != nil {
		v.prompt.err = AnswerRequired
		return app.Outcome{}
	}
	if text != "" {
		sel = append(sel, text)
	}
	v.prompt.answers = append(v.prompt.answers, sel)
	v.prompt.err = ""
	if i+1 < len(q.Items) {
		v.prompt.item++
		v.prompt.cursor, v.prompt.picked, v.prompt.text = 0, nil, nil
		return app.Outcome{}
	}
	raw, _ := json.Marshal(v.prompt.answers)
	// Keep the prompt: a failed reply leaves it open, an accepted one removes it
	// through question.replied. Reset the collected answers so a retry starts over.
	v.prompt.answers = nil
	v.prompt.item = 0
	return app.Outcome{Effects: []store.Effect{store.NewEffect(store.EffReplyQuestion,
		"session_id", id, "id", q.ID, "answers", string(raw))}}
}

// promptKey handles a typed key while a prompt is shown. It reports whether the
// key was consumed; the composer gets no key while a prompt is open.
func (v *View) promptKey(env app.Env, id string, a activePrompt, k dialogs.Key) (app.Outcome, bool) {
	if a.perm != nil {
		switch k.Text {
		case "1", "y", "Y":
			return v.replyPermission(id, *a.perm, wire.ReplyAllowOnce), true
		case "2", "a", "A":
			return v.replyPermission(id, *a.perm, wire.ReplyAllowAlways), true
		case "3", "d", "D", "n", "N":
			return v.replyPermission(id, *a.perm, wire.ReplyReject), true
		}
		return app.Outcome{}, k.Text != ""
	}
	it := a.q.Items[min(v.prompt.item, len(a.q.Items)-1)]
	onText := v.prompt.cursor == len(it.Options)
	switch {
	case k.Is("backspace") && onText:
		if n := len(v.prompt.text); n > 0 {
			v.prompt.text = v.prompt.text[:n-1]
		}
		v.prompt.err = ""
		return app.Outcome{}, true
	case k.Text == " " && it.Multiple && !onText:
		if v.prompt.picked == nil {
			v.prompt.picked = map[int]bool{}
		}
		v.prompt.picked[v.prompt.cursor] = !v.prompt.picked[v.prompt.cursor]
		v.prompt.err = ""
		return app.Outcome{}, true
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		if !onText {
			// A digit picks the option; other text moves to the free-text row.
			if n, err := strconv.Atoi(k.Text); err == nil && n >= 1 && n <= len(it.Options) {
				v.prompt.cursor = n - 1
				return app.Outcome{}, true
			}
			v.prompt.cursor = len(it.Options)
		}
		v.prompt.text = append(v.prompt.text, []rune(strings.ReplaceAll(k.Text, "\n", " "))...)
		v.prompt.err = ""
		return app.Outcome{}, true
	}
	return app.Outcome{}, false
}
