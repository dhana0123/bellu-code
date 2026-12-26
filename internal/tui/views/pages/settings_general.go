package pages

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The settings fields of the web search backend and the formatters. The field
// names are the keys of the Core configuration (Requirements 21.144 and
// 21.145).
const (
	fieldWebSearch  = "websearch"
	fieldFormatters = "formatters"
)

// Web search choices: the label, the id and the JSON value written for it. A
// choice with no value removes the key, so the Core asks on first use.
var webSearchChoices = []struct{ ID, Label, JSON string }{
	{"ask", "Ask on first use", ""},
	{"off", "Off", "false"},
	{"exa", "Exa", `{"provider":"exa"}`},
	{"tavily", "Tavily", `{"provider":"tavily"}`},
}

// WebSearchLabel is the label of the `websearch` value of a configuration.
func WebSearchLabel(cfg api.Config) string {
	raw, ok := cfg[fieldWebSearch]
	if !ok {
		return "Ask on first use"
	}
	var on bool
	if json.Unmarshal(raw, &on) == nil && !on {
		return "Off"
	}
	var obj struct {
		Provider string `json:"provider"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		for _, c := range webSearchChoices {
			if c.ID == obj.Provider {
				return c.Label
			}
		}
	}
	return "Ask on first use"
}

// WebSearchJSON is the JSON value that sets the backend id; "" removes the key.
func WebSearchJSON(id string) (string, bool) {
	for _, c := range webSearchChoices {
		if c.ID == id {
			return c.JSON, true
		}
	}
	return "", false
}

// Formatter is one custom formatter entry (Requirement 21.145).
type Formatter struct {
	Name       string
	Command    []string
	Extensions []string
	Disabled   bool
}

// FormatterMode is the form of the `formatters` value.
type FormatterMode string

// The forms: Off for false or no value, Built-in for true, Custom for an
// object of entries.
const (
	FormattersOff     FormatterMode = "Off"
	FormattersBuiltIn FormatterMode = "Built-in"
	FormattersCustom  FormatterMode = "Custom"
)

// ParseFormatters reads the `formatters` value of a configuration and returns
// its form and, for the object form, the entries in file order.
func ParseFormatters(cfg api.Config) (FormatterMode, []Formatter) {
	raw, ok := cfg[fieldFormatters]
	if !ok {
		return FormattersOff, nil
	}
	var on bool
	if json.Unmarshal(raw, &on) == nil {
		if on {
			return FormattersBuiltIn, nil
		}
		return FormattersOff, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return FormattersOff, nil
	}
	var out []Formatter
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			break
		}
		var e struct {
			Command    []string `json:"command"`
			Extensions []string `json:"extensions"`
			Disabled   *bool    `json:"disabled"`
		}
		if dec.Decode(&e) != nil {
			break
		}
		out = append(out, Formatter{Name: kt.(string), Command: e.Command, Extensions: e.Extensions, Disabled: e.Disabled != nil && *e.Disabled})
	}
	return FormattersCustom, out
}

func (f Formatter) json() string {
	e := map[string]any{}
	if len(f.Command) > 0 {
		e["command"] = f.Command
	}
	if len(f.Extensions) > 0 {
		e["extensions"] = f.Extensions
	}
	if f.Disabled {
		e["disabled"] = true
	}
	return jsonOf(e)
}

func (f Formatter) row() string {
	txt := f.Name
	if len(f.Command) > 0 {
		txt += "  " + strings.Join(f.Command, " ")
	} else {
		txt += "  (built-in command)"
	}
	if len(f.Extensions) > 0 {
		txt += "  " + strings.Join(f.Extensions, " ")
	}
	if f.Disabled {
		txt += "  disabled"
	}
	return txt
}

// SplitList splits text on commas and spaces and drops empty parts.
func SplitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

// genRef says what a row of the General page stands for.
type genRef struct {
	kind  string // "field", "websearch", "formatters", "entry" or "err"
	field int
	name  string
}

// generalLayout builds the rows of the General page: the fields, the web
// search backend and the formatters with their custom entries. A Core error of
// a field sits right under it (Requirements 21.146 and 11.11).
func (v *Settings) generalLayout() ([]line, []genRef) {
	var out []line
	var refs []genRef
	add := func(l line, r genRef) { out, refs = append(out, l), append(refs, r) }
	errRow := func(key string) {
		if e := v.fieldErr[key]; e != "" {
			add(line{Text: "    ^ " + e, Tok: tokError, Head: true}, genRef{kind: "err"})
		}
	}
	for i, f := range settingsFields["general"] {
		add(line{Text: f.Label + ": " + f.show(v.cfg)}, genRef{kind: "field", field: i})
		errRow(f.key())
	}
	add(line{Text: "Web search: " + WebSearchLabel(v.cfg)}, genRef{kind: fieldWebSearch})
	errRow(fieldWebSearch)
	mode, entries := ParseFormatters(v.cfg)
	label := string(mode)
	if mode == FormattersCustom {
		label = "Built-in and custom (" + itoa(len(entries)) + ")"
	}
	add(line{Text: "Formatters: " + label}, genRef{kind: fieldFormatters})
	errRow(fieldFormatters)
	for _, e := range entries {
		add(line{Text: "    " + e.row()}, genRef{kind: "entry", name: e.Name})
	}
	return out, refs
}

func itoa(n int) string { return strconv.Itoa(n) }

// generalRef is what the selected row of the General page stands for.
func (v *Settings) generalRef() genRef {
	_, refs := v.generalLayout()
	if v.sel < 0 || v.sel >= len(refs) {
		return genRef{kind: "err"}
	}
	return refs[v.sel]
}

// activateGeneral acts on the selected row of the General page.
func (v *Settings) activateGeneral(_ app.Env, enter bool) app.Outcome {
	r := v.generalRef()
	switch r.kind {
	case "field":
		return v.edit(settingsFields["general"][r.field], enter)
	case fieldWebSearch:
		if !enter {
			return app.Outcome{}
		}
		var items []dialogs.Item
		for _, c := range webSearchChoices {
			items = append(items, dialogs.Item{ID: c.ID, Title: c.Label})
		}
		return app.Outcome{Msgs: []any{openChoose(app.PageSettings, "websearch", "Web search backend", items)}}
	case fieldFormatters:
		if !enter {
			return app.Outcome{}
		}
		return app.Outcome{Msgs: []any{openChoose(app.PageSettings, "formatters", "Formatters", []dialogs.Item{
			{ID: "off", Title: "Off"}, {ID: "builtin", Title: "Built-in"}, {ID: "add", Title: "Add a custom formatter"}})}}
	case "entry":
		if !enter {
			return app.Outcome{}
		}
		return app.Outcome{Msgs: []any{openChoose(app.PageSettings, "formatter-entry", "Formatter "+r.name, []dialogs.Item{
			{ID: "toggle", Title: "Turn on or off"}, {ID: "command", Title: "Change the command"},
			{ID: "extensions", Title: "Change the extensions"}, {ID: "remove", Title: "Remove"}}, r.name)}}
	}
	return app.Outcome{}
}

// writeJSON sends a config write of a JSON value; an empty value removes the
// key.
func (v *Settings) writeJSON(field string, path []string, value string) app.Outcome {
	delete(v.fieldErr, field)
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageSettings, "general", app.OpConfigSet,
		"path", jsonOf(path), "kind", "json", "value", value, "field", field)}}
}

func (v *Settings) entry(name string) (Formatter, bool) {
	_, es := ParseFormatters(v.cfg)
	for _, e := range es {
		if e.Name == name {
			return e, true
		}
	}
	return Formatter{}, false
}

// generalChosen handles a value picked in a dialog of the General page.
func (v *Settings) generalChosen(c chosen) app.Outcome {
	switch c.Key {
	case "websearch":
		val, ok := WebSearchJSON(c.Value)
		if !ok {
			return app.Outcome{}
		}
		return v.writeJSON(fieldWebSearch, []string{fieldWebSearch}, val)
	case "formatters":
		switch c.Value {
		case "off":
			return v.writeJSON(fieldFormatters, []string{fieldFormatters}, "false")
		case "builtin":
			return v.writeJSON(fieldFormatters, []string{fieldFormatters}, "true")
		case "add":
			return app.Outcome{Msgs: []any{openInput(app.PageSettings, "fmt-name", "Formatter name", "")}}
		}
	case "formatter-entry":
		e, ok := v.entry(c.Extra)
		if !ok {
			return app.Outcome{}
		}
		switch c.Value {
		case "toggle":
			e.Disabled = !e.Disabled
			return v.writeJSON(fieldFormatters, []string{fieldFormatters, e.Name}, e.json())
		case "remove":
			return v.writeJSON(fieldFormatters, []string{fieldFormatters, e.Name}, "")
		case "command":
			return app.Outcome{Msgs: []any{openInput(app.PageSettings, "fmt-command-edit", "Command of "+e.Name+" (use $FILE for the file)", strings.Join(e.Command, " "), e.Name)}}
		case "extensions":
			return app.Outcome{Msgs: []any{openInput(app.PageSettings, "fmt-ext-edit", "Extensions of "+e.Name+", for example .go .mod", strings.Join(e.Extensions, " "), e.Name)}}
		}
	}
	return app.Outcome{}
}

// sep joins the parts a chain of input dialogs carries along.
const sep = "\x1f"

// generalInput handles a text typed in a dialog of the General page. Adding a
// formatter asks for its name, command and extensions in turn.
func (v *Settings) generalInput(in input) app.Outcome {
	switch in.Key {
	case "fmt-name":
		if in.Value == "" {
			return app.Outcome{}
		}
		return app.Outcome{Msgs: []any{openInput(app.PageSettings, "fmt-command", "Command of "+in.Value+" (use $FILE for the file)", "", in.Value)}}
	case "fmt-command":
		if in.Value == "" {
			return app.Outcome{}
		}
		return app.Outcome{Msgs: []any{openInput(app.PageSettings, "fmt-ext", "Extensions of "+in.Extra+", for example .go .mod", "", in.Extra+sep+in.Value)}}
	case "fmt-ext":
		name, cmd, _ := strings.Cut(in.Extra, sep)
		f := Formatter{Name: name, Command: strings.Fields(cmd), Extensions: SplitList(in.Value)}
		return v.writeJSON(fieldFormatters, []string{fieldFormatters, name}, f.json())
	case "fmt-command-edit", "fmt-ext-edit":
		e, ok := v.entry(in.Extra)
		if !ok {
			return app.Outcome{}
		}
		if in.Key == "fmt-command-edit" {
			e.Command = strings.Fields(in.Value)
		} else {
			e.Extensions = SplitList(in.Value)
		}
		return v.writeJSON(fieldFormatters, []string{fieldFormatters, e.Name}, e.json())
	}
	return app.Outcome{}
}
