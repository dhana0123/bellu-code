package command

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"pgregory.net/rapid"
)

var nameGen = rapid.StringMatching(`[a-z][a-z0-9-]{0,5}`)

func entryGen() *rapid.Generator[Entry] {
	return rapid.Custom(func(t *rapid.T) Entry {
		return Entry{
			Name:        nameGen.Draw(t, "name"),
			Description: rapid.StringMatching(`[a-z ]{0,10}`).Draw(t, "desc"),
			Source:      rapid.StringMatching(`[a-z]{1,6}`).Draw(t, "source"),
			Template:    rapid.StringMatching(`[a-z ]{0,10}`).Draw(t, "tpl"),
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 43: Command merge keeps one entry per name, from the highest-precedence source
// **Validates: Requirements 23.1, 23.2, 23.8, 12.1**
func TestProperty43MergePrecedence(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		layers := rapid.SliceOfN(rapid.SliceOfN(entryGen(), 0, 6), 0, 5).Draw(rt, "layers")
		want := map[string]Entry{}
		for _, l := range layers {
			for _, e := range l {
				want[e.Name] = e
			}
		}
		got := Merge(layers...)
		if len(got) != len(want) {
			rt.Fatalf("got %d entries, want %d", len(got), len(want))
		}
		for i, e := range got {
			if !reflect.DeepEqual(e, want[e.Name]) {
				rt.Fatalf("entry %q = %+v, want %+v", e.Name, e, want[e.Name])
			}
			if i > 0 && got[i-1].Name >= e.Name {
				rt.Fatalf("not sorted or duplicate at %d", i)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 44: Command front matter parsing round-trips its declared fields
// **Validates: Requirements 23.3**
func TestProperty44FrontMatterRoundTrip(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		word := rapid.StringMatching(`[A-Za-z][A-Za-z0-9 :#-]{0,15}[A-Za-z0-9]`)
		meta := map[string]any{}
		for _, k := range []string{"description", "agent", "model"} {
			if rapid.Bool().Draw(rt, "has "+k) {
				meta[k] = word.Draw(rt, k)
			}
		}
		if rapid.Bool().Draw(rt, "has subagent") {
			meta["subagent"] = rapid.Bool().Draw(rt, "subagent")
		}
		body := rapid.StringMatching(`[A-Za-z0-9 $\n.]{0,60}`).Draw(rt, "body")
		var data string
		if len(meta) == 0 && rapid.Bool().Draw(rt, "bare") {
			data = body
		} else {
			y, err := yaml.Marshal(meta)
			if err != nil {
				rt.Fatal(err)
			}
			if len(meta) == 0 {
				y = nil
			}
			data = "---\n" + string(y) + "---\n" + body
		}
		e, err := Parse("x", []byte(data))
		if err != nil {
			rt.Fatalf("parse: %v\n%s", err, data)
		}
		s := func(k string) string { v, _ := meta[k].(string); return v }
		if e.Description != s("description") || e.Agent != s("agent") || e.Model != s("model") {
			rt.Fatalf("fields mismatch: %+v vs %v", e, meta)
		}
		if b, ok := meta["subagent"].(bool); ok {
			if e.Subagent == nil || *e.Subagent != b {
				rt.Fatalf("subagent mismatch: %v", e.Subagent)
			}
		} else if e.Subagent != nil {
			rt.Fatalf("unexpected subagent")
		}
		if e.Template != body {
			rt.Fatalf("template %q, want %q", e.Template, body)
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 45: $ARGUMENTS expansion is single-pass and total
// **Validates: Requirements 23.4, 23.5**
func TestProperty45ExpandSinglePass(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		piece := rapid.SampledFrom([]string{"$ARGUMENTS", "$ARG", "a", " ", "\n", "$", "ARGUMENTS", "x"})
		tpl := strings.Join(rapid.SliceOfN(piece, 0, 8).Draw(rt, "tpl"), "")
		args := strings.Join(rapid.SliceOfN(piece, 0, 6).Draw(rt, "args"), "")
		got := Expand(tpl, args)
		switch {
		case strings.Contains(tpl, "$ARGUMENTS"):
			parts := strings.Split(tpl, "$ARGUMENTS")
			if want := strings.Join(parts, args); got != want {
				rt.Fatalf("got %q, want %q", got, want)
			}
		case args == "":
			if got != tpl {
				rt.Fatalf("got %q, want unchanged %q", got, tpl)
			}
		default:
			if got != tpl+"\n\n"+args {
				rt.Fatalf("got %q", got)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 46: Command filtering by prefix keeps exactly the matches, in order
// **Validates: Requirements 23.9**
func TestProperty46FilterPrefix(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		list := rapid.SliceOfN(entryGen(), 0, 10).Draw(rt, "list")
		prefix := rapid.StringMatching(`[a-z0-9-]{0,3}`).Draw(rt, "prefix")
		got := FilterPrefix(list, prefix)
		want := []Entry{}
		for _, e := range list {
			if strings.HasPrefix(e.Name, prefix) {
				want = append(want, e)
			}
		}
		if !reflect.DeepEqual(got, want) {
			rt.Fatalf("got %+v, want %+v", got, want)
		}
	})
}
