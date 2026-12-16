package migrate_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

const oracleCorpusDir = "../../../testdata/fixtures/migrate/corpus"

type oracleCase struct {
	name   string
	legacy []byte
	want   map[string]any
}

func oracleLoadCorpus(t testing.TB) []oracleCase {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(oracleCorpusDir, "case-*.jsonc"))
	if err != nil || len(files) == 0 {
		t.Fatalf("recorded corpus missing under %s: %v", oracleCorpusDir, err)
	}
	sort.Strings(files)
	var cases []oracleCase
	for _, f := range files {
		legacy, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(strings.TrimSuffix(f, ".jsonc") + ".oracle.json")
		if err != nil {
			t.Fatal(err)
		}
		var want map[string]any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("%s oracle: %v", f, err)
		}
		cases = append(cases, oracleCase{name: filepath.Base(f), legacy: legacy, want: want})
	}
	return cases
}

// oracleView projects the effective Bellu settings onto the neutral shape the
// oracle recorder writes (see testdata/fixtures/migrate/record-oracle.ts).
func oracleView(c config.Config) map[string]any {
	out := map[string]any{}
	set := func(k, v string) {
		if v != "" {
			out[k] = v
		}
	}
	set("model", c.Model)
	set("small_model", c.SmallModel)
	set("default_agent", c.DefaultAgent)
	set("username", c.Username)
	set("update", c.Update)
	set("shell", c.Shell)
	if len(c.Instructions) > 0 {
		out["instructions"] = oracleStrings(c.Instructions)
	}

	agents := map[string]any{}
	for name, a := range c.Agents {
		m := map[string]any{}
		for k, v := range map[string]string{"model": a.Model, "prompt": a.Prompt, "description": a.Description, "mode": a.Mode, "color": a.Color} {
			if v != "" {
				m[k] = v
			}
		}
		if a.Hidden != nil {
			m["hidden"] = *a.Hidden
		}
		if a.Disabled != nil {
			m["disabled"] = *a.Disabled
		}
		if a.Steps != 0 {
			m["steps"] = float64(a.Steps)
		}
		agents[name] = m
	}
	out["agents"] = agents

	commands := map[string]any{}
	for name, cmd := range c.Commands {
		m := map[string]any{"template": cmd.Template}
		for k, v := range map[string]string{"description": cmd.Description, "agent": cmd.Agent, "model": cmd.Model} {
			if v != "" {
				m[k] = v
			}
		}
		if cmd.Subagent != nil {
			m["subagent"] = *cmd.Subagent
		}
		commands[name] = m
	}
	out["commands"] = commands

	perms := map[string]any{}
	for tool, r := range c.Permissions {
		var rules []any
		if r.Patterns == nil {
			rules = append(rules, []any{"*", r.Action})
		}
		for _, p := range r.Patterns {
			rules = append(rules, []any{p.Pattern, p.Action})
		}
		perms[tool] = rules
	}
	out["permissions"] = perms

	providers := map[string]any{}
	for id, p := range c.Providers {
		m := map[string]any{}
		if p.Name != "" {
			m["name"] = p.Name
		}
		if len(p.Env) > 0 {
			m["env"] = oracleStrings(p.Env)
		}
		providers[id] = m
	}
	out["providers"] = providers
	return out
}

func oracleStrings(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

// Feature: bellu-code-clean-rebuild, Property 46: Migration matches the reference loader
// **Validates: Requirements 19.7**
func TestPropertyMigrationMatchesReferenceLoader(t *testing.T) {
	cases := oracleLoadCorpus(t)
	dirs := legacynames.LegacyProjectDirs()
	var fileNames []string
	for name := range legacynames.ConfigFiles() {
		fileNames = append(fileNames, name)
	}
	sort.Strings(fileNames)

	rapid.Check(t, func(t *rapid.T) {
		tc := cases[rapid.IntRange(0, len(cases)-1).Draw(t, "case index")]
		dir := rapid.SampledFrom(dirs).Draw(t, "legacy dir")
		file := rapid.SampledFrom(fileNames).Draw(t, "legacy file")
		withSchema := rapid.Bool().Draw(t, "with schema")

		root, err := os.MkdirTemp("", "oracle-root-")
		if err != nil {
			t.Fatal(err)
		}
		state, err := os.MkdirTemp("", "oracle-state-")
		if err != nil {
			t.Fatal(err)
		}
		home, err := os.MkdirTemp("", "oracle-home-")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			for _, d := range []string{root, state, home} {
				os.RemoveAll(d)
			}
		}()

		legacy := string(tc.legacy)
		if withSchema {
			legacy = strings.Replace(legacy, "{", `{"$schema": "`+legacynames.SchemaURLs()[0]+`",`, 1)
		}
		path := filepath.Join(root, dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
			t.Fatal(err)
		}

		out := migrate.MigrateProject(root, oracleOptions(state))
		if out.Status != migrate.StatusMigrated {
			t.Fatalf("%s: status %s, err %v", tc.name, out.Status, out.Err)
		}
		if out.ReportPath != "" {
			rep, _ := os.ReadFile(out.ReportPath)
			t.Fatalf("%s: unexpected unconverted keys: %s", tc.name, rep)
		}

		res, err := config.Load(config.Options{
			Project: root,
			Home:    home,
			Getenv:  func(string) string { return "" },
		})
		if err != nil {
			t.Fatalf("%s: load migrated config: %v", tc.name, err)
		}
		got := oracleView(res.Config)
		for k, v := range got {
			if m, ok := v.(map[string]any); ok && len(m) == 0 {
				delete(got, k)
			}
		}
		want := map[string]any{}
		for k, v := range tc.want {
			if m, ok := v.(map[string]any); ok && len(m) == 0 {
				continue
			}
			want[k] = v
		}
		if !reflect.DeepEqual(got, want) {
			g, _ := json.MarshalIndent(got, "", " ")
			w, _ := json.MarshalIndent(want, "", " ")
			t.Fatalf("%s differs from the recorded reference settings\n got: %s\nwant: %s", tc.name, g, w)
		}
	})
}

func oracleOptions(state string) migrate.Options {
	return migrate.Options{StateDir: state, Validate: func(src string, doc []byte) error {
		_, err := config.Parse(src, doc)
		return err
	}}
}
