package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseAcceptsJSONC(t *testing.T) {
	l, err := Parse("a.jsonc", []byte("// c\n{\n  \"model\": \"x/y\", /* c */\n  \"skills\": [\"a\",],\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Model != "x/y" || len(l.Config.Skills) != 1 {
		t.Fatalf("got %+v", l.Config)
	}
}

func TestParseErrorLocations(t *testing.T) {
	cases := []struct {
		name, doc, path string
		line, col       int
	}{
		{"unknown key", "{\n  \"model\": \"x/y\",\n  \"bogus\": 1\n}", "bogus", 3, 3},
		{"wrong type", "{\n  \"server\": {\n    \"port\": \"x\"\n  }\n}", "server.port", 3, 5},
		{"array item", "{\"skills\": [\"a\", 2]}", "skills.1", 1, 18},
		{"root array", "  [1]", "", 1, 3},
		{"syntax", "{\n \"model\" \"x\"\n}", "", 2, 0},
	}
	for _, c := range cases {
		_, err := Parse("f.json", []byte(c.doc))
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("%s: want ParseError, got %v", c.name, err)
		}
		if pe.Path != c.path || pe.Line != c.line || (c.col != 0 && pe.Col != c.col) {
			t.Errorf("%s: got %+v", c.name, pe)
		}
		if pe.Source != "f.json" || pe.Reason == "" {
			t.Errorf("%s: bad source/reason %+v", c.name, pe)
		}
	}
}

func TestReadFileMissingIsSkipped(t *testing.T) {
	_, ok, err := ReadFile(filepath.Join(t.TempDir(), "nope.json"))
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	p := filepath.Join(t.TempDir(), "bellu.jsonc")
	os.WriteFile(p, []byte("{}"), 0o600)
	if _, ok, err := ReadFile(p); !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
