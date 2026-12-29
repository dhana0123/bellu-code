package composerui

import (
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Owners of a UI. Results of effects carry the owner so each view takes only
// its own.
const (
	OwnerHome    = "home"
	OwnerSession = "session"
)

// Effect kinds the Controller handles.
const (
	EffSlashLoad store.EffectKind = "composer_slash_load" // owner, session_id
	EffMention   store.EffectKind = "composer_mention"    // owner, session_id, query
	EffAttach    store.EffectKind = "composer_attach"     // owner, session_id, path, text
)

// MaxRows is the most popup rows drawn at once. The popup holds up to
// composer.PopupLimit entries and scrolls.
const MaxRows = 8

// SlashLoaded is the result of EffSlashLoad.
type SlashLoaded struct {
	Owner     string
	SessionID string
	Items     []composer.Item
	Err       string
}

// MentionFound is the result of EffMention: files from the Core search and
// the agents that match, already merged.
type MentionFound struct {
	Owner string
	Query string
	Items []composer.Item
	Err   string
}

// Attached is the result of EffAttach. With Fallback set the pasted text was
// not an uploadable file and Text is to be pasted as it is.
type Attached struct {
	Owner     string
	SessionID string
	Att       composer.Attachment
	Fallback  bool
	Text      string
	Err       string
}

// UI holds the popups of one composer.
type UI struct {
	owner      string
	slash      *composer.Popup
	mention    *composer.Popup
	slashItems []composer.Item
	query      string
}

// New creates the popups of the composer of owner.
func New(owner string) *UI {
	return &UI{owner: owner, slash: composer.NewPopup(composer.SlashPopup), mention: composer.NewPopup(composer.MentionPopup),
		slashItems: MergeAliases(nil)}
}

// Open reports whether a popup is showing.
func (u *UI) Open() bool { return u.slash.Open() || u.mention.Open() }

func (u *UI) active() *composer.Popup {
	if u.slash.Open() {
		return u.slash
	}
	if u.mention.Open() {
		return u.mention
	}
	return nil
}

// Sync re-evaluates the popups from the input. It returns the effects that
// load the items of a popup that just opened or whose query changed.
func (u *UI) Sync(in *composer.Input, sessionID string) []store.Effect {
	var effs []store.Effect
	text, cur := in.Buffer.Text(), in.Cursor()
	was := u.slash.Open()
	if u.slash.Update(text, cur) && !was {
		u.slash.SetItems(u.slashItems)
		effs = append(effs, store.NewEffect(EffSlashLoad, "owner", u.owner, "session_id", sessionID))
	}
	was = u.mention.Open()
	if u.mention.Update(text, cur) {
		if q := u.mention.Query(); !was || q != u.query {
			u.query = q
			u.mention.SetLoading(true)
			effs = append(effs, store.NewEffect(EffMention, "owner", u.owner, "session_id", sessionID, "query", q))
		}
	} else {
		u.query = ""
	}
	return effs
}

// Nav handles a navigation key while a popup is open: "up", "down", "tab",
// "shift+tab", "enter" or "esc". handled is false when the key is not for the
// popup, for example enter after the command was typed in full.
func (u *UI) Nav(in *composer.Input, nav, sessionID string) (handled bool, effs []store.Effect) {
	p := u.active()
	if p == nil {
		return false, nil
	}
	switch nav {
	case "up", "shift+tab":
		p.Move(-1)
		return true, nil
	case "down":
		p.Move(1)
		return true, nil
	case "esc":
		p.Dismiss()
		return true, nil
	case "tab", "enter":
		it, ok := p.Selected()
		if !ok {
			return false, nil
		}
		if nav == "enter" && p == u.slash && strings.EqualFold(p.Query(), it.Name) {
			return false, nil // typed in full: enter runs the command
		}
		if !p.Accept(in) {
			return false, nil
		}
		return true, u.Sync(in, sessionID)
	}
	return false, nil
}

// Message applies the result of a popup effect. It returns the messages to
// show (error toasts).
func (u *UI) Message(msg any, in *composer.Input, sessionID string, now int64) []any {
	toast := func(text string) []any {
		return []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText(text), At: now}}
	}
	switch m := msg.(type) {
	case SlashLoaded:
		if m.Owner != u.owner {
			return nil
		}
		if m.Err != "" {
			return toast("Could not load the commands: " + m.Err)
		}
		u.slashItems = MergeAliases(m.Items)
		u.slash.SetItems(u.slashItems)
	case MentionFound:
		if m.Owner != u.owner || !u.mention.Open() || m.Query != u.query {
			return nil
		}
		u.mention.SetItems(m.Items)
		if m.Err != "" {
			return toast("Could not search the files: " + m.Err)
		}
	case Pasted:
		return u.messagePasted(m, in, sessionID, toast)
	case PendingUploaded:
		return u.messageUploaded(m, in, sessionID, toast)
	case Attached:
		if m.Owner != u.owner || m.SessionID != sessionID {
			return nil
		}
		switch {
		case m.Err != "":
			return toast("Could not attach the file: " + m.Err)
		case m.Fallback:
			if in.Paste(m.Text) != nil {
				in.Insert(m.Text)
			}
		default:
			if err := in.InsertChip(composer.Chip{Kind: composer.ChipAttachment, Label: m.Att.Name, Ref: m.Att.Ref, Mime: m.Att.Mime}); err != nil {
				return toast("Could not attach the file: " + err.Error())
			}
		}
	}
	return nil
}

// Handles reports whether msg is a result this package produces.
func Handles(msg any) bool {
	switch msg.(type) {
	case SlashLoaded, MentionFound, Attached, Pasted, PendingUploaded:
		return true
	}
	return false
}

// Paste handles pasted text. A path to an image or document becomes an upload
// (the chip appears after it succeeds); text over five lines becomes a paste
// chip; anything else is inserted as it is. sessionID is "" when no session
// exists yet (Home), where an existing file becomes a pending attachment.
func (u *UI) Paste(in *composer.Input, sessionID, text string) []store.Effect {
	if sessionID != "" {
		if p, ok := AttachPath(text); ok {
			return []store.Effect{store.NewEffect(EffAttach, "owner", u.owner, "session_id", sessionID, "path", p, "text", text)}
		}
	} else if pasteFile(in, text) {
		return u.Sync(in, sessionID) // Home_View: a pending chip, uploaded after the session exists
	}
	if in.Paste(text) != nil {
		in.Insert(text)
	}
	return u.Sync(in, sessionID)
}

// attachTypes lists the file types a paste can upload.
var attachTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp", ".svg": "image/svg+xml",
	".pdf": "application/pdf", ".txt": "text/plain", ".md": "text/markdown",
	".csv": "text/csv", ".json": "application/json", ".doc": "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

// MimeFor returns the media type of an attachable file name.
func MimeFor(path string) string {
	if m, ok := attachTypes[strings.ToLower(filepath.Ext(path))]; ok {
		return m
	}
	return "application/octet-stream"
}

// AttachPath reports whether pasted text is the path of an image or document
// and returns the cleaned path. Quotes, a file:// prefix and backslash-escaped
// spaces are removed. Only absolute paths and paths starting with ~/, ./ or
// ../ count.
func AttachPath(text string) (string, bool) {
	s := strings.TrimSpace(text)
	if s == "" || strings.ContainsAny(s, "\n\r") {
		return "", false
	}
	if n := len(s); n >= 2 && (s[0] == '\'' || s[0] == '"') && s[n-1] == s[0] {
		s = s[1 : n-1]
	}
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, `\ `, " ")
	if _, ok := attachTypes[strings.ToLower(filepath.Ext(s))]; !ok {
		return "", false
	}
	if !(filepath.IsAbs(s) || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")) {
		return "", false
	}
	return s, true
}

// Rows draws the open popup, at most max rows, selected row marked. It
// returns nil when no popup is open.
func (u *UI) Rows(w, max int) []string {
	p := u.active()
	if p == nil || max < 1 {
		return nil
	}
	rows, empty := p.Rows()
	if empty && p.Loading() {
		return []string{render.Truncate("  Searching…", w)}
	}
	start := 0
	if sel := p.Index(); sel >= max {
		start = sel - max + 1
	}
	end := min(len(rows), start+max)
	trigger := "/"
	if p == u.mention {
		trigger = "@"
	}
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		it := rows[i]
		if empty {
			out = append(out, render.Truncate("  "+it.Name, w))
			continue
		}
		mark := "  "
		if i == p.Index() {
			mark = "▸ "
		}
		line := mark + trigger + it.Name
		if it.Kind == "agent" {
			line += " (agent)"
		}
		if it.Detail != "" {
			line += "  " + strings.ReplaceAll(it.Detail, "\n", " ")
		}
		out = append(out, render.Truncate(line, w))
	}
	return out
}

// PopupRows draws the popup as a gray panel w cells wide: the command in the
// strong text and its description in the weak text, the selected row on the
// brand fill with dark text. Without color it is Rows.
func (u *UI) PopupRows(w, max int, prof theme.Profile) []string {
	plain := u.Rows(w, max)
	bg := render.TokenBGSGR(prof, "surface-raised-base")
	if len(plain) == 0 || bg == "" || prof.NoColor {
		return plain
	}
	p := u.active()
	rows, empty := p.Rows()
	start := 0
	if sel := p.Index(); sel >= max {
		start = sel - max + 1
	}
	trigger := "/"
	if p == u.mention {
		trigger = "@"
	}
	strong, weak := render.TokenSGR(prof, "text-strong"), render.TokenSGR(prof, "text-weak")
	fill := render.BG(theme.BrandFill.R, theme.BrandFill.G, theme.BrandFill.B) + render.FG(12, 12, 12)
	out := make([]string, 0, len(plain))
	for k, l := range plain {
		i := start + k
		if empty || i >= len(rows) {
			out = append(out, bg+weak+render.Truncate(l, w)+strings.Repeat(" ", max0(w-render.Width(l)))+render.Reset)
			continue
		}
		it := rows[i]
		name := " " + trigger + it.Name
		if it.Kind == "agent" {
			name += " (agent)"
		}
		detail := ""
		if it.Detail != "" {
			detail = "  " + strings.ReplaceAll(it.Detail, "\n", " ")
		}
		// The name column is as wide as the longest shown name, so the
		// descriptions line up.
		nw := 0
		for j := start; j < start+len(plain) && j < len(rows); j++ {
			nw = maxInt(nw, render.Width(" "+trigger+rows[j].Name))
		}
		nw = minInt(nw+1, w/2)
		name = render.Truncate(name, nw)
		name += strings.Repeat(" ", max0(nw-render.Width(name)))
		detail = render.Truncate(detail, max0(w-nw))
		pad := strings.Repeat(" ", max0(w-render.Width(name)-render.Width(detail)))
		if i == p.Index() {
			out = append(out, fill+render.Bold+name+detail+pad+render.Reset)
			continue
		}
		out = append(out, bg+strong+name+weak+detail+pad+render.Reset)
	}
	return out
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ComposerMessage marks the results as changes of the composer.
func (SlashLoaded) ComposerMessage() {}

// ComposerMessage marks the results as changes of the composer.
func (MentionFound) ComposerMessage() {}

// ComposerMessage marks the results as changes of the composer.
func (Attached) ComposerMessage() {}
