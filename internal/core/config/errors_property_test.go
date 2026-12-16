package config

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 3: Config errors point at the fault
//
// **Validates: Requirements 6.3**

// member is one top-level line group of a generated document. The member whose
// fault is set reports its own position; for nested faults, the fault sits on
// the line at offset faultLine inside text, at column faultCol.
type member struct {
	text      string // full text, may span several lines, no trailing comma
	fault     bool
	faultLine int // 0-based line inside text
	faultCol  int // 1-based column
	path      string
}

var validMembers = []string{
	`"model": "acme/fast"`,
	`"username": "ada"`,
	`"update": "notify"`,
	`"skills": ["a", "b"]`,
	`"compaction": {"auto": true}`,
	"\"server\": {\n    \"port\": 8080\n  }",
	`"runtime": {}`,
}

func TestPropertyConfigErrorsPointAtFault(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kind := rapid.SampledFrom([]string{"type", "range", "unknown", "syntax"}).Draw(t, "kind")
		bad := member{fault: true}
		switch kind {
		case "type":
			switch rapid.IntRange(0, 2).Draw(t, "typeVariant") {
			case 0:
				bad.text, bad.path = `"username": 5`, "username"
			case 1:
				bad.text, bad.path = `"skills": ["a", 2]`, "skills.1"
				bad.faultCol = 3 + len(`"skills": ["a", `)
			default:
				bad.text, bad.path = "\"server\": {\n    \"port\": \"x\"\n  }", "server.port"
				bad.faultLine, bad.faultCol = 1, 5
			}
		case "range":
			if rapid.Bool().Draw(t, "low") {
				bad.text = fmt.Sprintf("\"server\": {\n    \"port\": %d\n  }", rapid.IntRange(-1000, 0).Draw(t, "n"))
			} else {
				bad.text = fmt.Sprintf("\"server\": {\n    \"port\": %d\n  }", rapid.IntRange(65536, 1<<20).Draw(t, "n"))
			}
			bad.path, bad.faultLine, bad.faultCol = "server.port", 1, 5
		case "unknown":
			name := "x_" + rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "name")
			bad.text, bad.path = fmt.Sprintf(`"%s": 1`, name), name
		case "syntax":
			bad.text = `@`
		}
		if bad.faultCol == 0 {
			bad.faultCol = 3
		}

		// Other members: distinct from the faulty top-level key.
		badKey := strings.SplitN(bad.text, `"`, 3)
		var others []member
		for _, v := range rapid.SliceOfNDistinct(rapid.SampledFrom(validMembers), 0, len(validMembers), rapid.ID[string]).Draw(t, "others") {
			if len(badKey) > 1 && strings.HasPrefix(v, `"`+badKey[1]+`"`) {
				continue
			}
			others = append(others, member{text: v})
		}
		pos := rapid.IntRange(0, len(others)).Draw(t, "pos")
		all := append(append(append([]member{}, others[:pos]...), bad), others[pos:]...)

		var b strings.Builder
		line := 1
		emit := func(s string) {
			b.WriteString(s)
			line += strings.Count(s, "\n")
		}
		if rapid.Bool().Draw(t, "headerComment") {
			emit("// leading comment\n")
		}
		emit("{\n")
		wantLine := 0
		for i, m := range all {
			if rapid.Bool().Draw(t, "comment") {
				emit("  // note\n")
			}
			if rapid.Bool().Draw(t, "block") {
				emit("  /* a\n  b */\n")
			}
			if m.fault {
				wantLine = line + m.faultLine
			}
			sep := ","
			if i == len(all)-1 && rapid.Bool().Draw(t, "noTrailing") {
				sep = ""
			}
			emit("  " + m.text + sep + "\n")
		}
		emit("}\n")
		doc := b.String()

		_, err := Parse("cfg/bellu.jsonc", []byte(doc))
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("want *ParseError, got %v\n%s", err, doc)
		}
		if pe.Source != "cfg/bellu.jsonc" {
			t.Fatalf("source %q\n%s", pe.Source, doc)
		}
		if pe.Line != wantLine {
			t.Fatalf("line = %d, want %d (%+v)\n%s", pe.Line, wantLine, pe, doc)
		}
		if kind == "syntax" {
			if pe.Col < 1 {
				t.Fatalf("col = %d, want >= 1\n%s", pe.Col, doc)
			}
			return
		}
		if pe.Col != bad.faultCol {
			t.Fatalf("col = %d, want %d (%+v)\n%s", pe.Col, bad.faultCol, pe, doc)
		}
		if pe.Path != bad.path {
			t.Fatalf("path = %q, want %q\n%s", pe.Path, bad.path, doc)
		}
	})
}

// A non-object root yields one root diagnostic at the value's position.
func TestPropertyNonObjectRootSingleDiagnostic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		root := rapid.SampledFrom([]string{"[]", "[1]", `"s"`, "12", "true", "null"}).Draw(t, "root")
		pad := rapid.StringMatching(`( {0,4}\n){0,3} {0,4}`).Draw(t, "pad")
		_, err := Parse("r.json", []byte(pad+root))
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("want *ParseError, got %v", err)
		}
		if pe.Path != "" || pe.Source != "r.json" {
			t.Fatalf("got %+v", pe)
		}
		wantLine := strings.Count(pad, "\n") + 1
		wantCol := len(pad[strings.LastIndex(pad, "\n")+1:]) + 1
		if pe.Line != wantLine || pe.Col != wantCol {
			t.Fatalf("at %d:%d, want %d:%d", pe.Line, pe.Col, wantLine, wantCol)
		}
	})
}
