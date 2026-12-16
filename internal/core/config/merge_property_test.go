package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 2: Layer merge follows precedence
//
// **Validates: Requirements 6.1, 6.8**

// modelMerge is the reference model. It works on decoded JSON, not on the Go
// structs: objects merge key by key, every other value (scalars, arrays) from
// the higher layer replaces the lower one. A permission rule is atomic because
// the order of its patterns matters, so its object is replaced as a whole.
func modelMerge(dst, src any, path []string) any {
	sm, sok := src.(map[string]any)
	dm, dok := dst.(map[string]any)
	if !sok || !dok || isPermissionRule(path) {
		return src
	}
	out := make(map[string]any, len(dm)+len(sm))
	for k, v := range dm {
		out[k] = v
	}
	for k, v := range sm {
		if old, ok := out[k]; ok {
			out[k] = modelMerge(old, v, append(append([]string{}, path...), k))
		} else {
			out[k] = v
		}
	}
	return out
}

// isPermissionRule reports whether path is permissions.<tool> or
// agents.<name>.permissions.<tool>.
func isPermissionRule(p []string) bool {
	switch len(p) {
	case 2:
		return p[0] == "permissions"
	case 4:
		return p[0] == "agents" && p[2] == "permissions"
	}
	return false
}

func decodeJSON(t *rapid.T, b []byte) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	delete(m, "$schema")
	return m
}

func TestPropertyLayerMergeFollowsPrecedence(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		global := rtConfig().Draw(t, "global")
		project := rtConfig().Draw(t, "project")
		env := rtConfig().Draw(t, "env")

		root, err := os.MkdirTemp("", "merge-prop-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		home, projectDir := filepath.Join(root, "home"), filepath.Join(root, "project")
		write := func(dir string, c Config) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "bellu.json"), Print(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(GlobalDir(home), global)
		write(projectDir, project)
		envContent := string(Print(env))

		res, err := Load(Options{
			Home:    home,
			Project: projectDir,
			Getenv: func(k string) string {
				if k == EnvConfigContent {
					return envContent
				}
				return ""
			},
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		var want any = decodeJSON(t, Print(Default()))
		for _, layer := range []Config{global, project, env} {
			want = modelMerge(want, decodeJSON(t, Print(layer)), nil)
		}
		got := decodeJSON(t, Print(res.Config))

		if !reflect.DeepEqual(got, want) {
			wantJSON, _ := json.MarshalIndent(want, "", "  ")
			gotJSON, _ := json.MarshalIndent(got, "", "  ")
			t.Fatalf("merged config differs from the model\nwant:\n%s\ngot:\n%s", wantJSON, gotJSON)
		}
	})
}
