package pages

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Dialog kinds the pages of task 22.10 register. A choose dialog answers with
// the id of the chosen item and an input dialog with the typed text, both as
// messages the page that opened them reads (they carry its name), so the page
// decides what the answer does.
const (
	DialogChoose store.DialogKind = "pages.choose"
	DialogInput  store.DialogKind = "pages.input"
	DialogInfo   store.DialogKind = "pages.info"
)

// chosen is the answer of a choose dialog.
type chosen struct{ Page, Key, Value, Extra string }

// input is the answer of an input dialog.
type input struct{ Page, Key, Value, Extra string }

// openChoose opens a list of items; extra rides along to the answer.
func openChoose(page, key, title string, items []dialogs.Item, extra ...string) store.DialogOpened {
	b, _ := json.Marshal(items)
	args := map[string]string{"page": page, "key": key, "title": title, "items": string(b)}
	if len(extra) > 0 {
		args["extra"] = extra[0]
	}
	return store.DialogOpened{Dialog: store.DialogState{Kind: DialogChoose, Args: args}}
}

// openInput opens a one-line input; an empty answer is allowed.
func openInput(page, key, title, initial string, extra ...string) store.DialogOpened {
	args := map[string]string{"page": page, "key": key, "title": title, "initial": initial}
	if len(extra) > 0 {
		args["extra"] = extra[0]
	}
	return store.DialogOpened{Dialog: store.DialogState{Kind: DialogInput, Args: args}}
}

// openInfo opens a message the user closes with enter or esc.
func openInfo(title, text string) store.DialogOpened {
	return store.DialogOpened{Dialog: store.DialogState{Kind: DialogInfo, Args: map[string]string{"title": title, "text": text}}}
}

func registerExtDialogs(reg *app.Registry) {
	reg.Dialog(DialogChoose, func(_ app.Env, d store.DialogState) *app.DialogEntry {
		var items []dialogs.Item
		_ = json.Unmarshal([]byte(d.Args["items"]), &items)
		sel := dialogs.NewSelect(d.Args["title"], items)
		a := d.Args
		return &app.DialogEntry{Dialog: sel, Done: func(_ app.Env, r dialogs.Result) app.Outcome {
			id, _ := r.Value.(string)
			if !r.Accepted || id == "" {
				return app.Outcome{}
			}
			return app.Outcome{Msgs: []any{chosen{Page: a["page"], Key: a["key"], Value: id, Extra: a["extra"]}}}
		}}
	})
	reg.Dialog(DialogInput, func(_ app.Env, d store.DialogState) *app.DialogEntry {
		p := dialogs.NewPrompt(d.Args["title"], d.Args["initial"])
		a := d.Args
		return &app.DialogEntry{Dialog: p, Done: func(_ app.Env, r dialogs.Result) app.Outcome {
			v, _ := r.Value.(string)
			if !r.Accepted {
				return app.Outcome{}
			}
			return app.Outcome{Msgs: []any{input{Page: a["page"], Key: a["key"], Value: strings.TrimSpace(v), Extra: a["extra"]}}}
		}}
	})
	reg.Dialog(DialogInfo, func(_ app.Env, d store.DialogState) *app.DialogEntry {
		return &app.DialogEntry{Dialog: dialogs.NewAlert(d.Args["title"], d.Args["text"])}
	})
}
