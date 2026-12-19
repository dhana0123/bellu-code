package httpapi

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func findGet(e *env, id, query string, limit int) (int, []string) {
	u := "/api/session/" + id + "/find?query=" + url.QueryEscape(query)
	if limit > 0 {
		u += "&limit=" + strconv.Itoa(limit)
	}
	rec := e.do("GET", u, "")
	if rec.Code != 200 {
		return rec.Code, nil
	}
	return rec.Code, decode[FsFindResult](e.t, rec).Paths
}

func mkFiles(t testing.TB, root string, rels []string) {
	for _, r := range rels {
		p := filepath.Join(root, filepath.FromSlash(r))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFsFind(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	mkFiles(t, e.dir, []string{"src/deep/dir/main.go", "main.go", "docs/maintain.md", ".hidden/main.go", "ignored/main.go", "node/readme.txt", "src/Main_test.go", ".gitignore"})
	if err := os.WriteFile(filepath.Join(e.dir, ".gitignore"), []byte("ignored/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, got := findGet(e, s.ID, "MAIN", 0)
	if code != 200 {
		t.Fatalf("code %d", code)
	}
	want := []string{"main.go", "docs/maintain.md", "src/Main_test.go", "src/deep/dir/main.go"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", got, want)
	}
	if _, got := findGet(e, s.ID, "dsmi", 0); len(got) != 1 || got[0] != "docs/maintain.md" {
		t.Fatalf("path subsequence: %v", got)
	}
	if _, got := findGet(e, s.ID, "main", 2); len(got) != 2 {
		t.Fatalf("limit: %v", got)
	}
	if code, _ := findGet(e, s.ID, "x", 0); code != 200 {
		t.Fatalf("code %d", code)
	}
	if rec := e.do("GET", "/api/session/ses_missing/find?query=a", ""); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 38: fs.find results are
// subsequence matches, capped and outside hidden/ignored folders.
//
// Validates: Requirements 22.1
func TestFsFindProperty38(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	seg := rapid.StringMatching(`\\.?[a-cA-C_]{1,3}`)
	rapid.Check(t, func(t *rapid.T) {
		root := e.dir
		tops := map[string]bool{".gitignore": true}
		defer func() {
			for n := range tops {
				_ = os.RemoveAll(filepath.Join(root, n))
			}
		}()
		rels := rapid.SliceOfN(rapid.SliceOfN(seg, 1, 4), 0, 120).Draw(t, "tree")
		var files []string
		for _, parts := range rels {
			files = append(files, strings.Join(parts, "/"))
		}
		ignoredDir := rapid.Bool().Draw(t, "ignore")
		for _, f := range files {
			tops[strings.Split(f, "/")[0]] = true
			p := filepath.Join(root, filepath.FromSlash(f))
			if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
				_ = os.WriteFile(p, []byte("x"), 0o644)
			}
		}
		if ignoredDir {
			_ = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("a/\n"), 0o644)
		}
		query := rapid.StringMatching(`[a-cA-C]{0,4}`).Draw(t, "query")
		limit := rapid.IntRange(0, 80).Draw(t, "limit")
		code, got := findGet(e, s.ID, query, limit)
		if code != 200 {
			t.Fatalf("code %d", code)
		}
		if len(got) > 50 || (limit > 0 && len(got) > limit) {
			t.Fatalf("too many: %d (limit %d)", len(got), limit)
		}
		for _, p := range got {
			if !isSubsequence(strings.ToLower(query), strings.ToLower(p)) {
				t.Fatalf("%q does not contain %q in order", p, query)
			}
			segs := strings.Split(p, "/")
			for i, sg := range segs {
				if strings.HasPrefix(sg, ".") {
					t.Fatalf("hidden entry in %q", p)
				}
				if ignoredDir && i < len(segs)-1 && sg == "a" {
					t.Fatalf("ignored folder in %q", p)
				}
			}
		}
	})
}
