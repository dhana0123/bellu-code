package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"

	"github.com/tailscale/hujson"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

// Unconverted is one legacy key that has no Bellu counterpart (or whose value
// the Bellu schema rejects). It goes to the migration report (Requirement 19.8).
type Unconverted struct {
	Source string          `json:"source"`
	Key    string          `json:"key"`
	Value  json.RawMessage `json:"value"`
	Reason string          `json:"reason"`
}

// keyRenames maps legacy top-level keys whose Bellu name differs.
var keyRenames = map[string]string{
	"agent":      "agents",
	"command":    "commands",
	"permission": "permissions",
	"provider":   "providers",
	"autoupdate": "update",
}

// nestedRenames maps a legacy top-level section to the per-entry keys whose
// Bellu name differs (command.<name>.subtask, agent.<name>.disable, ...).
var nestedRenames = map[string]map[string]string{
	"command": {"subtask": "subagent"},
	"agent":   {"disable": "disabled", "maxSteps": "steps"},
}

// renameNested renames keys inside each entry of a section object, keeping
// comments. When both the legacy and the Bellu key are present the Bellu key
// wins (as in the reference loader) and the legacy one is dropped.
func renameNested(section *hujson.Value, renames map[string]string) {
	sec, ok := section.Value.(*hujson.Object)
	if !ok {
		return
	}
	for i := range sec.Members {
		entry, ok := sec.Members[i].Value.Value.(*hujson.Object)
		if !ok {
			continue
		}
		has := map[string]bool{}
		for _, m := range entry.Members {
			if l, ok := m.Name.Value.(hujson.Literal); ok {
				has[l.String()] = true
			}
		}
		kept := entry.Members[:0]
		for _, m := range entry.Members {
			if l, ok := m.Name.Value.(hujson.Literal); ok {
				if to, ok := renames[l.String()]; ok {
					if has[to] {
						continue
					}
					m.Name.Value = hujson.String(to)
				}
			}
			kept = append(kept, m)
		}
		entry.Members = kept
	}
}

// pathRewriter rewrites legacy folder and file names inside string values.
type pathRewriter struct {
	rules []rewriteRule
}

type rewriteRule struct {
	re   *regexp.Regexp
	repl string
}

func newPathRewriter() pathRewriter {
	var r pathRewriter
	add := func(expr, repl string) {
		r.rules = append(r.rules, rewriteRule{re: regexp.MustCompile(expr), repl: repl})
	}
	dirs := legacynames.ProjectDirs()
	names := make([]string, 0, len(dirs))
	for d := range dirs {
		names = append(names, d)
	}
	sort.Strings(names)
	for _, d := range names {
		add(`(^|[^\w.-])`+regexp.QuoteMeta(d)+`($|[/\\])`, "${1}"+dirs[d]+"${2}")
	}
	files := legacynames.ConfigFiles()
	names = names[:0]
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		add(`(^|[^\w.-])`+regexp.QuoteMeta(f)+`($|[^\w.-])`, "${1}"+files[f]+"${2}")
	}
	g := regexp.QuoteMeta(legacynames.GlobalConfigDirName)
	add(`(\.config/)`+g+`($|[/\\])`, "${1}"+legacynames.BelluGlobalDirName+"${2}")
	d := regexp.QuoteMeta(legacynames.GlobalDataDirName)
	add(`(\.local/share/)`+d+`($|[/\\])`, "${1}"+legacynames.BelluGlobalDirName+"${2}")
	return r
}

func (r pathRewriter) rewrite(s string) string {
	for _, rule := range r.rules {
		// Applied twice so that adjacent matches (a/x/a) that share a
		// separator are both rewritten.
		s = rule.re.ReplaceAllString(s, rule.repl)
		s = rule.re.ReplaceAllString(s, rule.repl)
	}
	return s
}

func (r pathRewriter) rewriteValue(v *hujson.Value) {
	switch t := v.Value.(type) {
	case *hujson.Object:
		for i := range t.Members {
			r.rewriteValue(&t.Members[i].Value)
		}
	case *hujson.Array:
		for i := range t.Elements {
			r.rewriteValue(&t.Elements[i])
		}
	case hujson.Literal:
		if t.Kind() != '"' {
			return
		}
		old := t.String()
		if n := r.rewrite(old); n != old {
			v.Value = hujson.String(n)
		}
	}
}

// convertConfig converts the legacy config document src into a Bellu_Config
// document in the same format. Comments and formatting of kept members stay.
// Keys that cannot be converted are removed from the output and returned.
// A document that is not valid JSONC is an error.
func convertConfig(source string, src []byte, validate Validator) ([]byte, []Unconverted, error) {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	root, err := hujson.Parse(src)
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", source, err)
	}
	obj, ok := root.Value.(*hujson.Object)
	if !ok {
		return nil, nil, fmt.Errorf("parse %s: root must be an object", source)
	}
	rw := newPathRewriter()
	legacySchemas := map[string]bool{}
	for _, u := range legacynames.SchemaURLs() {
		legacySchemas[u] = true
	}

	var report []Unconverted
	var kept []hujson.ObjectMember
	seen := map[string]string{} // Bellu key -> legacy key that supplied it
	var carry []byte            // comments that led a dropped member
	for _, m := range obj.Members {
		lit, ok := m.Name.Value.(hujson.Literal)
		if !ok {
			continue
		}
		before := m.Name.BeforeExtra
		drop := func() { carry = append(carry, bytes.TrimSpace(before)...); carry = append(carry, '\n') }
		key := lit.String()
		orig := standard(m.Value)
		reject := func(reason string) {
			report = append(report, Unconverted{Source: source, Key: key, Value: orig, Reason: reason})
			drop()
		}

		target := key
		if t, ok := keyRenames[key]; ok {
			target = t
		}
		if prev, dup := seen[target]; dup {
			reject(fmt.Sprintf("conflicts with %q, which already supplies %q", prev, target))
			continue
		}

		val := m.Value.Clone()
		switch {
		case key == "$schema":
			if s, ok := val.Value.(hujson.Literal); ok && s.Kind() == '"' && legacySchemas[s.String()] {
				val.Value = hujson.String(legacynames.BelluSchemaURL)
			}
		case key == "autoupdate":
			nv, ok := convertAutoupdate(val)
			if !ok {
				reject("unsupported value for the update setting")
				continue
			}
			val.Value = nv
		default:
			rw.rewriteValue(&val)
			if nested, ok := nestedRenames[key]; ok {
				renameNested(&val, nested)
			}
		}

		if err := checkKey(source, target, val, validate); err != nil {
			reject(err.Error())
			continue
		}
		seen[target] = key
		if c := bytes.TrimSpace(carry); len(c) > 0 {
			m.Name.BeforeExtra = append(append(append([]byte("\n  "), c...), '\n', ' ', ' '), bytes.TrimSpace(m.Name.BeforeExtra)...)
			carry = nil
		}
		m.Name.Value = hujson.String(target)
		m.Value = val
		kept = append(kept, m)
	}
	obj.Members = kept
	if c := bytes.TrimSpace(carry); len(c) > 0 && len(kept) == 0 {
		obj.AfterExtra = append(append([]byte("\n  "), c...), '\n')
	}
	out := root.Pack()
	if len(bytes.TrimSpace(out)) == 0 {
		out = []byte("{}\n")
	}
	return out, report, nil
}

// convertAutoupdate maps the legacy autoupdate value (true, false, "notify").
func convertAutoupdate(v hujson.Value) (hujson.ValueTrimmed, bool) {
	lit, ok := v.Value.(hujson.Literal)
	if !ok {
		return nil, false
	}
	switch {
	case lit.Kind() == 't':
		return hujson.String("auto"), true
	case lit.Kind() == 'f':
		return hujson.String("disable"), true
	case lit.Kind() == '"' && lit.String() == "notify":
		return hujson.String("notify"), true
	}
	return nil, false
}

// Validator checks one config document against the Bellu config schema. The
// config package imports this one, so the caller supplies it (normally a
// wrapper around config.Parse).
type Validator func(source string, doc []byte) error

// checkKey validates `{target: value}`; a nil validate accepts everything.
func checkKey(source, target string, val hujson.Value, validate Validator) error {
	if validate == nil {
		return nil
	}
	std, err := hujson.Standardize(val.Pack())
	if err != nil {
		return err
	}
	k, _ := json.Marshal(target)
	doc := append(append(append([]byte("{"), k...), ':'), std...)
	doc = append(doc, '}')
	if err := validate(source, doc); err != nil {
		return fmt.Errorf("not accepted by the Bellu config schema: %w", err)
	}
	return nil
}

func standard(v hujson.Value) json.RawMessage {
	std, err := hujson.Standardize(v.Pack())
	if err != nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(bytes.TrimSpace(std))
}
