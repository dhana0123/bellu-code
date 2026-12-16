package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

func opts(state string) migrate.Options {
	return migrate.Options{StateDir: state, Validate: func(src string, doc []byte) error {
		_, err := config.Parse(src, doc)
		return err
	}}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func upstreamDir() string { return legacynames.LegacyProjectDirs()[0] }

func upstreamFile(ext string) string {
	for k, v := range legacynames.ConfigFiles() {
		if v == "bellu"+ext && !strings.HasPrefix(k, "bellucode") {
			return k
		}
	}
	return ""
}

func TestMigrateProjectConvertsJSONCKeepingComments(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	legacy := filepath.Join(root, upstreamDir())
	schema := legacynames.SchemaURLs()[0]
	src := "{\n  // pick a model\n  \"$schema\": \"" + schema + "\",\n  \"model\": \"anthropic/claude\",\n" +
		"  \"autoupdate\": false,\n  \"instructions\": [\"" + upstreamDir() + "/rules.md\"],\n" +
		"  \"share\": \"auto\", /* unknown */\n  \"username\": \"ann\",\n}\n"
	write(t, filepath.Join(legacy, upstreamFile(".jsonc")), src)
	write(t, filepath.Join(legacy, "agents", "a.md"), "hello")
	oldTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	cfgPath := filepath.Join(legacy, upstreamFile(".jsonc"))
	if err := os.Chtimes(cfgPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	out := migrate.MigrateProject(root, opts(state))
	if out.Status != migrate.StatusMigrated {
		t.Fatalf("status %s err %v", out.Status, out.Err)
	}
	target := filepath.Join(root, legacynames.BelluProjectDir)
	got := read(t, filepath.Join(target, "bellu.jsonc"))
	for _, want := range []string{"// pick a model", legacynames.BelluSchemaURL, `"update": "disable"`, legacynames.BelluProjectDir + "/rules.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("converted file lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "share") {
		t.Errorf("unconvertible key kept:\n%s", got)
	}
	if _, err := config.Parse("x", []byte(got)); err != nil {
		t.Errorf("converted file does not parse: %v", err)
	}
	if read(t, filepath.Join(target, "agents", "a.md")) != "hello" {
		t.Error("non-config file not copied")
	}
	if rep := read(t, filepath.Join(target, migrate.ReportFileName)); !strings.Contains(rep, `"share"`) || out.ReportPath == "" {
		t.Errorf("report missing share: %s", rep)
	}
	// legacy tree unchanged
	if read(t, cfgPath) != src {
		t.Error("legacy file changed")
	}
	if st, _ := os.Stat(cfgPath); !st.ModTime().Equal(oldTime) {
		t.Error("legacy mtime changed")
	}
}

func TestMigrateRunsOnce(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, upstreamDir(), upstreamFile(".json")), `{"model":"a/b"}`)
	if o := migrate.MigrateProject(root, opts(state)); o.Status != migrate.StatusMigrated {
		t.Fatalf("first: %+v", o)
	}
	edited := filepath.Join(root, legacynames.BelluProjectDir, "bellu.json")
	write(t, edited, `{"model":"edited/x"}`)
	if o := migrate.MigrateProject(root, opts(state)); o.Status != migrate.StatusAlreadyDone {
		t.Fatalf("second: %+v", o)
	}
	if read(t, edited) != `{"model":"edited/x"}` {
		t.Error("edit overwritten")
	}
}

func TestMigrateSkipsWhenBelluFolderExists(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, upstreamDir(), "x.txt"), "x")
	write(t, filepath.Join(root, legacynames.BelluProjectDir, "keep.txt"), "k")
	if o := migrate.MigrateProject(root, opts(state)); o.Status != migrate.StatusSkippedExists {
		t.Fatalf("%+v", o)
	}
	if _, err := os.Stat(filepath.Join(root, legacynames.BelluProjectDir, "x.txt")); err == nil {
		t.Error("files merged into existing folder")
	}
	if o := migrate.MigrateProject(root, opts(state)); o.Status != migrate.StatusAlreadyDone {
		t.Fatalf("marker not written: %+v", o)
	}
}

func TestMigrateFailureCleansUpAndRetries(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	legacy := filepath.Join(root, upstreamDir())
	write(t, filepath.Join(legacy, "a.txt"), "a")
	write(t, filepath.Join(legacy, upstreamFile(".json")), `{ not json`)
	o := migrate.MigrateProject(root, opts(state))
	if o.Status != migrate.StatusFailed || o.Err == nil {
		t.Fatalf("%+v", o)
	}
	if !strings.Contains(o.Err.Error(), upstreamFile(".json")) {
		t.Errorf("error does not name the file: %v", o.Err)
	}
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		if e.Name() != upstreamDir() {
			t.Errorf("partial folder left: %s", e.Name())
		}
	}
	// fix the file; the next start migrates
	write(t, filepath.Join(legacy, upstreamFile(".json")), `{}`)
	if o := migrate.MigrateProject(root, opts(state)); o.Status != migrate.StatusMigrated {
		t.Fatalf("retry: %+v", o)
	}
}

func TestMigrateGlobalRewritesGlobalPaths(t *testing.T) {
	cfgHome, state := t.TempDir(), t.TempDir()
	legacy := filepath.Join(cfgHome, legacynames.GlobalConfigDirName)
	write(t, filepath.Join(legacy, "bellucode.json"),
		`{"instructions":["~/.config/`+legacynames.GlobalConfigDirName+`/AGENTS.md"],"agent":{"x":{"prompt":"p"}}}`)
	if o := migrate.MigrateGlobal(cfgHome, opts(state)); o.Status != migrate.StatusMigrated {
		t.Fatalf("%+v", o)
	}
	got := read(t, filepath.Join(cfgHome, legacynames.BelluGlobalDirName, "bellu.json"))
	if !strings.Contains(got, "~/.config/"+legacynames.BelluGlobalDirName+"/AGENTS.md") || !strings.Contains(got, `"agents"`) {
		t.Errorf("not converted: %s", got)
	}
}
