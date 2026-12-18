package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func envMap(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadPrecedence(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	write(t, filepath.Join(GlobalDir(home), "bellu.json"), `{"model":"a/global-json","username":"u","server":{"hostname":"0.0.0.0","port":1111},"skills":["g"]}`)
	write(t, filepath.Join(GlobalDir(home), "bellu.jsonc"), `{"model":"a/global-jsonc" /* c */,}`)
	write(t, filepath.Join(proj, "bellu.json"), `{"server":{"port":2222},"skills":["p"],"agents":{"x":{"prompt":"p"}}}`)
	write(t, filepath.Join(proj, ".bellu", "bellu.jsonc"), `{"agents":{"x":{"steps":3}},"small_model":"a/small"}`)

	res, err := Load(Options{Home: home, Project: proj, Getenv: envMap(map[string]string{
		"BELLU_PORT":           "3333",
		"BELLU_CONFIG_CONTENT": `{"small_model":"a/inline"}`,
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := res.Config
	if c.Model != "a/global-jsonc" {
		t.Errorf("model = %q, want .jsonc to win over .json", c.Model)
	}
	if c.Username != "u" {
		t.Errorf("username lost: %q", c.Username)
	}
	if c.Server.Hostname != "0.0.0.0" || c.Server.Port != 3333 {
		t.Errorf("server = %+v", c.Server)
	}
	if len(c.Skills) != 1 || c.Skills[0] != "p" {
		t.Errorf("skills = %v, arrays must replace", c.Skills)
	}
	if a := c.Agents["x"]; a.Prompt != "p" || a.Steps != 3 {
		t.Errorf("agent = %+v, objects must merge", a)
	}
	if c.SmallModel != "a/inline" {
		t.Errorf("small_model = %q, want inline content last", c.SmallModel)
	}
	if c.BSKG.TTLHours != DefaultBSKGTTLHours {
		t.Errorf("default lost: %+v", c.BSKG)
	}
}

func TestLoadMissingFilesSkipped(t *testing.T) {
	res, err := Load(Options{Home: t.TempDir(), Project: t.TempDir(), Getenv: envMap(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Config.Server.Port != DefaultPort {
		t.Errorf("port = %d", res.Config.Server.Port)
	}
}

func TestEnvErrorsNameVariable(t *testing.T) {
	cases := map[string]string{
		"BELLU_PORT":                  "abc",
		"BELLU_BSKG_TTL_HOURS":        "9999",
		"BELLU_COMPACTION_AUTO":       "maybe",
		"BELLU_SCAN_JOB_TIMEOUT":      "soon",
		"BELLU_PERMISSIONS":           "{",
		"BELLU_CATALOG_URL":           "ftp://x",
		"BELLU_STREAM_IDLE_TIMEOUT_S": "5",
	}
	for name, val := range cases {
		_, err := Load(Options{Home: t.TempDir(), Getenv: envMap(map[string]string{name: val})})
		pes := ParseErrors(err)
		if len(pes) != 1 || pes[0].Source != name || pes[0].Line != 0 {
			t.Errorf("%s=%q: errors = %v", name, val, pes)
		}
	}
}

func TestEnvValuesParsedByType(t *testing.T) {
	res, err := Load(Options{Home: t.TempDir(), Getenv: envMap(map[string]string{
		"BELLU_COMPACTION_AUTO": "false",
		"BELLU_MAX_RETRIES":     "0",
		"BELLU_PATHS_ALLOWED":   `["/a","/b"]`,
		"BELLU_PERMISSIONS":     `{"bash":{"*":"ask","git *":"allow"}}`,
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := res.Config
	if *c.Compaction.Auto || *c.Runtime.MaxRetries != 0 || len(c.Paths.Allowed) != 2 {
		t.Errorf("config = %+v", c)
	}
	if p := c.Permissions["bash"].Patterns; len(p) != 2 || p[1].Pattern != "git *" {
		t.Errorf("permissions = %+v", c.Permissions)
	}
}

func TestConfigContentErrorKeepsPosition(t *testing.T) {
	_, err := Load(Options{Home: t.TempDir(), Getenv: envMap(map[string]string{EnvConfigContent: "{\n  \"nope\": 1}"})})
	pes := ParseErrors(err)
	if len(pes) != 1 || pes[0].Source != EnvConfigContent || pes[0].Line != 2 {
		t.Errorf("errors = %v", pes)
	}
}

func TestResolvedGetenv(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	write(t, filepath.Join(proj, "bellu.json"), `{"bskg":{"url":"https://kg.example"}}`)
	res, err := Load(Options{Home: home, Project: proj, Getenv: envMap(map[string]string{
		"BELLU_PORT": "7000", "BELLU_GRAPH_DIR": "/g",
	})})
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"BELLU_PORT": "7000", "BELLU_BSKG_URL": "https://kg.example", "BELLU_GRAPH_DIR": "/g", "BELLU_HOSTNAME": "127.0.0.1",
	} {
		if got := res.Getenv(k); got != want {
			t.Errorf("Getenv(%s) = %q, want %q", k, got, want)
		}
	}
}

func TestFormattersForms(t *testing.T) {
	for _, tc := range []struct {
		in      string
		on      bool
		entries int
		print   string
	}{
		{`{}`, false, 0, ""},
		{`{"formatters": false}`, false, 0, `false`},
		{`{"formatters": true}`, true, 0, `true`},
		{`{"formatters": {}}`, true, 0, `{}`},
		{`{"formatters": {"b": {"disabled": true}, "a": {"command": ["fmt", "$FILE"], "extensions": [".x"], "environment": {"K": "v"}}}}`,
			true, 2, `{"b":{"disabled":true},"a":{"command":["fmt","$FILE"],"extensions":[".x"],"environment":{"K":"v"}}}`},
	} {
		layer, err := Parse("t.json", []byte(tc.in))
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		c := layer.Config
		if c.FormattersOn() != tc.on {
			t.Errorf("%s: on = %v", tc.in, c.FormattersOn())
		}
		if c.Formatters == nil {
			if tc.print != "" {
				t.Errorf("%s: value lost", tc.in)
			}
			continue
		}
		if len(c.Formatters.Entries) != tc.entries {
			t.Errorf("%s: entries %+v", tc.in, c.Formatters.Entries)
		}
		if tc.entries == 2 && (c.Formatters.Entries[0].Name != "b" || c.Formatters.Entries[1].Name != "a") {
			t.Errorf("%s: file order lost: %+v", tc.in, c.Formatters.Entries)
		}
		out, err := c.Formatters.MarshalJSON()
		if err != nil || string(out) != tc.print {
			t.Errorf("%s: printed %s (%v), want %s", tc.in, out, err, tc.print)
		}
		again, err := Parse("t.json", Print(c))
		if err != nil || again.Config.Formatters == nil || again.Config.Formatters.Enabled != c.Formatters.Enabled ||
			len(again.Config.Formatters.Entries) != len(c.Formatters.Entries) {
			t.Errorf("%s: round trip failed (%v)", tc.in, err)
		}
	}
	for _, bad := range []string{`"yes"`, `1`, `{"a": {"command": []}}`, `{"a": {"cmd": ["x"]}}`, `{"a": true}`, `{"a": {"extensions": ".go"}}`} {
		if _, err := Parse("t.json", []byte(`{"formatters": `+bad+`}`)); err == nil {
			t.Errorf("formatters %s: no error", bad)
		}
	}
}

func TestLoadFormattersReplacedWhole(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	write(t, filepath.Join(GlobalDir(home), "bellu.json"), `{"formatters": {"gofmt": {"disabled": true}}}`)
	res, err := Load(Options{Home: home, Project: proj, Getenv: envMap(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if f := res.Config.Formatters; !res.Config.FormattersOn() || len(f.Entries) != 1 || f.Entries[0].Name != "gofmt" {
		t.Fatalf("global layer: %+v", f)
	}
	write(t, filepath.Join(proj, "bellu.json"), `{"formatters": {"sqlfmt": {"command": ["sqlfmt", "$FILE"], "extensions": [".sql"]}}}`)
	write(t, filepath.Join(proj, ".bellu", "bellu.json"), `{"formatters": true}`)
	res, err = Load(Options{Home: home, Project: proj, Getenv: envMap(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if f := res.Config.Formatters; !f.Enabled || f.Entries != nil {
		t.Fatalf("true must replace the earlier objects: %+v", f)
	}
	res, err = Load(Options{Home: home, Project: proj, Getenv: envMap(map[string]string{EnvConfigContent: `{"formatters": false}`})})
	if err != nil {
		t.Fatal(err)
	}
	if res.Config.FormattersOn() {
		t.Fatalf("false must turn formatters off: %+v", res.Config.Formatters)
	}
	if def := Default(); def.FormattersOn() || def.Formatters != nil {
		t.Fatal("formatters must be off by default")
	}
}
