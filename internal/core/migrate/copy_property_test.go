package migrate_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/hujson"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

type faithEntry struct {
	data  []byte
	mtime time.Time
}

// faithSnapshot records every file under root: contents and modification time.
func faithSnapshot(t interface {
	Helper()
	Fatal(args ...any)
}, root string) map[string]faithEntry {
	t.Helper()
	out := map[string]faithEntry{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel+"/"] = faithEntry{}
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		out[rel] = faithEntry{data: b, mtime: st.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func faithStd(t *rapid.T, b []byte) map[string]json.RawMessage {
	std, err := hujson.Standardize(b)
	if err != nil {
		t.Fatalf("converted config is not valid JSONC: %v\n%s", err, b)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(std, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func faithJSON(t *rapid.T, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Feature: bellu-code-clean-rebuild, Property 44: Migration copies faithfully
// **Validates: Requirements 19.1, 19.3, 19.6, 19.8**
func TestPropertyMigrationCopiesFaithfully(t *testing.T) {
	base := t.TempDir()
	run := 0
	rapid.Check(t, func(t *rapid.T) {
		run++
		root := filepath.Join(base, fmt.Sprintf("r%d", run), "root")
		state := filepath.Join(base, fmt.Sprintf("r%d", run), "state")
		for _, d := range []string{root, state} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		forkLegacy := rapid.Bool().Draw(t, "forkFolder")
		dirName := upstreamDir()
		fileSrc := upstreamFile
		if forkLegacy {
			dirName = legacynames.LegacyProjectDirs()[1]
		}
		jsonc := rapid.Bool().Draw(t, "jsonc")
		ext := ".json"
		if jsonc {
			ext = ".jsonc"
		}
		cfgName := fileSrc(ext)
		if forkLegacy {
			cfgName = "bellucode" + ext
		}
		legacy := filepath.Join(root, dirName)

		// Plain files in nested folders.
		word := rapid.StringMatching(`[a-z]{1,6}`)
		nFiles := rapid.IntRange(0, 8).Draw(t, "nFiles")
		used := map[string]bool{}
		for i := 0; i < nFiles; i++ {
			depth := rapid.IntRange(0, 3).Draw(t, "depth")
			parts := make([]string, 0, depth+1)
			for d := 0; d < depth; d++ {
				parts = append(parts, word.Draw(t, "dir"))
			}
			parts = append(parts, fmt.Sprintf("f%d.%s", i, rapid.SampledFrom([]string{"md", "txt", "bin"}).Draw(t, "ext")))
			rel := filepath.Join(parts...)
			if used[rel] {
				continue
			}
			used[rel] = true
			p := filepath.Join(legacy, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, rapid.SliceOf(rapid.Byte()).Draw(t, "content"), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		// Config: recognized keys with plain values, a legacy-named key, a
		// legacy path, and unknown keys.
		recognized := map[string]string{}
		if rapid.Bool().Draw(t, "hasModel") {
			recognized["model"] = faithJSON(t, "p"+word.Draw(t, "p")+"/m"+word.Draw(t, "m"))
		}
		if rapid.Bool().Draw(t, "hasSmall") {
			recognized["small_model"] = faithJSON(t, "p"+word.Draw(t, "p")+"/m"+word.Draw(t, "m"))
		}
		if rapid.Bool().Draw(t, "hasUser") {
			recognized["username"] = faithJSON(t, word.Draw(t, "user"))
		}
		if rapid.Bool().Draw(t, "hasShell") {
			recognized["shell"] = faithJSON(t, "/bin/"+word.Draw(t, "sh"))
		}
		renamed := map[string]string{} // Bellu key -> value
		legacyKeys := map[string]string{}
		if rapid.Bool().Draw(t, "hasAgent") {
			v := `{"x":{"description":` + faithJSON(t, word.Draw(t, "desc")) + `}}`
			legacyKeys["agent"], renamed["agents"] = v, v
		}
		if rapid.Bool().Draw(t, "hasAutoupdate") {
			au := rapid.SampledFrom([]string{"true", "false", `"notify"`}).Draw(t, "au")
			legacyKeys["autoupdate"] = au
			renamed["update"] = map[string]string{"true": `"auto"`, "false": `"disable"`, `"notify"`: `"notify"`}[au]
		}
		wantInstr := ""
		if rapid.Bool().Draw(t, "hasInstr") {
			n := word.Draw(t, "instr")
			legacyKeys["instructions"] = `["` + dirName + `/` + n + `.md"]`
			wantInstr = `["` + legacynames.BelluProjectDir + `/` + n + `.md"]`
		}
		unknown := map[string]string{}
		for i, n := 0, rapid.IntRange(0, 3).Draw(t, "nUnknown"); i < n; i++ {
			unknown[fmt.Sprintf("zz_unknown_%d", i)] = faithJSON(t, word.Draw(t, "uv"))
		}
		withSchema := rapid.Bool().Draw(t, "schema")

		var members []string
		add := func(k, v string) {
			members = append(members, faithJSON(t, k)+": "+v)
		}
		if withSchema {
			add("$schema", faithJSON(t, legacynames.SchemaURLs()[rapid.IntRange(0, 2).Draw(t, "schemaIdx")]))
		}
		for _, m := range []map[string]string{recognized, legacyKeys, unknown} {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				add(k, m[k])
			}
		}
		var src string
		if jsonc {
			src = "{\n  // legacy settings\n  " + strings.Join(members, ", /* c */\n  ")
			if len(members) > 0 {
				src += ","
			}
			src += "\n}\n"
		} else {
			src = "{" + strings.Join(members, ",") + "}"
		}
		cfgPath := filepath.Join(legacy, cfgName)
		if err := os.MkdirAll(legacy, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		// Age every legacy file so an accidental write shows in the mtime.
		old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		_ = filepath.WalkDir(legacy, func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				_ = os.Chtimes(p, old, old)
			}
			return nil
		})
		before := faithSnapshot(t, legacy)

		out := migrate.MigrateProject(root, opts(state))
		if out.Status != migrate.StatusMigrated {
			t.Fatalf("status %s, err %v", out.Status, out.Err)
		}

		// Legacy tree unchanged in contents, names and modification times.
		after := faithSnapshot(t, legacy)
		if len(before) != len(after) {
			t.Fatalf("legacy tree changed: %d entries before, %d after", len(before), len(after))
		}
		for k, b := range before {
			a, ok := after[k]
			if !ok || !bytes.Equal(a.data, b.data) || !a.mtime.Equal(b.mtime) {
				t.Fatalf("legacy entry %q changed", k)
			}
		}

		target := filepath.Join(root, legacynames.BelluProjectDir)
		for rel, e := range before {
			if strings.HasSuffix(rel, "/") || rel == cfgName {
				continue
			}
			got, err := os.ReadFile(filepath.Join(target, rel))
			if err != nil {
				t.Fatalf("file %q missing from Bellu folder: %v", rel, err)
			}
			if !bytes.Equal(got, e.data) {
				t.Fatalf("file %q differs after copy", rel)
			}
		}
		for rel := range before {
			if strings.HasSuffix(rel, "/") {
				if st, err := os.Stat(filepath.Join(target, rel)); err != nil || !st.IsDir() {
					t.Fatalf("folder %q missing from Bellu folder", rel)
				}
			}
		}

		// Config: mapped name, same format, same recognized values.
		outCfg := filepath.Join(target, "bellu"+ext)
		raw, err := os.ReadFile(outCfg)
		if err != nil {
			t.Fatalf("converted config missing: %v", err)
		}
		other := "bellu.json"
		if !jsonc {
			other = "bellu.jsonc"
		}
		if _, err := os.Stat(filepath.Join(target, other)); err == nil {
			t.Fatalf("config written in the wrong format: %s", other)
		}
		if jsonc && !bytes.Contains(raw, []byte("// legacy settings")) {
			t.Fatalf("comment lost:\n%s", raw)
		}
		got := faithStd(t, raw)
		equal := func(key, want string) {
			g, ok := got[key]
			if !ok {
				t.Fatalf("key %q missing from converted config:\n%s", key, raw)
			}
			var gv, wv any
			if err := json.Unmarshal(g, &gv); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(want), &wv); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(gv) != fmt.Sprint(wv) {
				t.Fatalf("key %q = %s, want %s", key, g, want)
			}
		}
		for k, v := range recognized {
			equal(k, v)
		}
		for k, v := range renamed {
			equal(k, v)
		}
		if wantInstr != "" {
			equal("instructions", wantInstr)
		}
		if withSchema {
			equal("$schema", faithJSON(t, legacynames.BelluSchemaURL))
		}
		for k := range legacyKeys {
			if _, ok := got[k]; ok && k != "instructions" {
				t.Fatalf("legacy key %q still present", k)
			}
		}
		if _, err := config.Parse("converted", raw); err != nil {
			t.Fatalf("converted config rejected by the Config_Parser: %v\n%s", err, raw)
		}

		// Unknown keys leave the config and are listed in the report.
		if len(unknown) == 0 {
			if out.ReportPath != "" {
				t.Fatalf("unexpected report %s", out.ReportPath)
			}
			return
		}
		repBytes, err := os.ReadFile(filepath.Join(target, migrate.ReportFileName))
		if err != nil {
			t.Fatalf("report missing: %v", err)
		}
		var rep struct {
			Unconverted []migrate.Unconverted `json:"unconverted"`
		}
		if err := json.Unmarshal(repBytes, &rep); err != nil {
			t.Fatal(err)
		}
		listed := map[string]bool{}
		for _, u := range rep.Unconverted {
			listed[u.Key] = true
		}
		for k := range unknown {
			if _, ok := got[k]; ok {
				t.Fatalf("unknown key %q kept in config", k)
			}
			if !listed[k] {
				t.Fatalf("unknown key %q not in report: %s", k, repBytes)
			}
		}
		if len(rep.Unconverted) != len(unknown) {
			t.Fatalf("report lists %d keys, want %d: %s", len(rep.Unconverted), len(unknown), repBytes)
		}
	})
}
