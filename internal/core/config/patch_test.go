package config

import (
	"strings"
	"testing"
)

func TestPrintCanonical(t *testing.T) {
	got := string(Print(Config{Model: "a/b", Shell: "zsh"}))
	want := "{\n  \"$schema\": \"" + SchemaURL + "\",\n  \"model\": \"a/b\",\n  \"shell\": \"zsh\"\n}\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := string(Print(Config{})); got != "{\n  \"$schema\": \""+SchemaURL+"\"\n}\n" {
		t.Fatalf("empty: %q", got)
	}
}

func TestPrintRoundTrip(t *testing.T) {
	d := Default()
	d.Agents = map[string]Agent{"z": {Steps: 2}, "a": {Mode: "primary"}}
	d.Permissions = Permissions{"bash": {Patterns: []PatternRule{{"rm *", "deny"}, {"*", "ask"}}}, "read": {Action: "allow"}}
	first := Print(d)
	l, err := Parse("x", first)
	if err != nil {
		t.Fatal(err)
	}
	if second := Print(l.Config); string(second) != string(first) {
		t.Fatalf("not byte-identical:\n%s\n%s", first, second)
	}
}

func TestApplyPatchKeepsComments(t *testing.T) {
	src := "{\n  // my model\n  /* inline */ \"model\": \"a/b\", /* inline */\n  \"shell\": \"bash\",\n  \"server\": {\n    \"port\": 1000, // port\n  },\n}\n"
	out, err := ApplyPatch([]byte(src), map[string]any{
		"shell":  nil,
		"update": "notify",
		"server": map[string]any{"port": 2000, "hostname": "0.0.0.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, keep := range []string{"// my model", "// port", `"model": "a/b"`, "/* inline */"} {
		if !strings.Contains(s, keep) {
			t.Errorf("lost %q in:\n%s", keep, s)
		}
	}
	if strings.Contains(s, "shell") {
		t.Errorf("shell not removed:\n%s", s)
	}
	l, err := Parse("x", out)
	if err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	if l.Config.Update != "notify" || l.Config.Server.Port != 2000 || l.Config.Server.Hostname != "0.0.0.0" {
		t.Fatalf("bad result %+v\n%s", l.Config.Server, s)
	}
}

func TestApplyPatchEmptyAndNoop(t *testing.T) {
	out, err := ApplyPatch(nil, map[string]any{"shell": "zsh", "gone": nil})
	if err != nil {
		t.Fatal(err)
	}
	if l, err := Parse("x", out); err != nil || l.Config.Shell != "zsh" {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := ApplyPatch([]byte("[1]"), map[string]any{"a": 1}); err == nil {
		t.Fatal("want error for non-object root")
	}
}
