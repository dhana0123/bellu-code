package codegraph

// Property 32: Symbol ids are stable.
// **Validates: Requirements 14.7**

import (
	"fmt"
	"regexp"
	"sort"
	"testing"

	"pgregory.net/rapid"
)

// Golden vectors of SymbolBID computed independently from the design formula
// "bid:sym:" + lower(base32(SHA256(repo \x00 path \x00 kind \x00 qualified)))[:26].
func TestSymbolBIDGoldenVectors(t *testing.T) {
	cases := []struct{ repo, path, kind, qual, want string }{
		{"r1", "pkg/a.py", KindFunction, "f", "bid:sym:rquybgyzr7ilme7dhroj4pdxd3"},
		{"r1", "pkg/a.py", KindMethod, "C.m", "bid:sym:q3qmtodlwyll5bdvlskpmgl5yx"},
		{"r1", "pkg/a.py", KindClass, "C", "bid:sym:oxhrgpc6dmqcmsj774hozfpxp6"},
		{"r1", "src/main.go", KindClass, "Svc", "bid:sym:meukm4wa6upgv646w5jm67hwhn"},
		{"r2", "pkg/a.py", KindFunction, "f", "bid:sym:m5khwaccndj7ozmitnwtejl7vx"},
		// Backslash separators normalize to the same id.
		{"r1", `pkg\a.py`, KindFunction, "f", "bid:sym:rquybgyzr7ilme7dhroj4pdxd3"},
	}
	for _, c := range cases {
		if got := SymbolBID(c.repo, c.path, c.kind, c.qual); got != c.want {
			t.Errorf("SymbolBID(%q,%q,%q,%q) = %s, want %s", c.repo, c.path, c.kind, c.qual, got, c.want)
		}
	}
}

var idsBIDRe = regexp.MustCompile(`^bid:sym:[a-z2-7]{26}$`)

// idsByKey maps "path|kind|qualified" to the symbol id.
func idsByKey(res Resolution) map[string]string {
	m := map[string]string{}
	for _, s := range res.Symbols {
		m[fmt.Sprintf("%s|%s|%s", s.Path, s.Symbol.Kind, s.Symbol.Qualified)] = s.BID
	}
	return m
}

func idsExtractRepo(t *rapid.T, r *genRepo, shift string) []FileResult {
	src := r.Sources()
	var out []FileResult
	for _, p := range r.ValidPaths() {
		res := Extract(DetectLang(p), p, []byte(shift+string(src[p])))
		if len(res.Errors) > 0 {
			t.Fatalf("%s: unexpected errors %v", p, res.Errors)
		}
		out = append(out, res)
	}
	return out
}

func TestPropertySymbolIDsStable(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := genRepoGen(genRepoOpts{MaxFiles: 6}).Draw(t, "repo")
		files := idsExtractRepo(t, r, "")
		base := idsByKey(Resolve("repo", files, nil))
		if len(base) == 0 {
			t.Fatal("no symbols")
		}

		// Ids are well formed and distinct.
		seen := map[string]string{}
		for k, id := range base {
			if !idsBIDRe.MatchString(id) {
				t.Fatalf("%s: malformed id %q", k, id)
			}
			if o, dup := seen[id]; dup {
				t.Fatalf("id %s shared by %s and %s", id, o, k)
			}
			seen[id] = k
		}

		// Removing other files and adding a new one keeps the ids of a kept file.
		keep := rapid.IntRange(0, len(files)-1).Draw(t, "keep")
		subset := []FileResult{files[keep]}
		for i, f := range files {
			if i != keep && rapid.Bool().Draw(t, "retain") {
				subset = append(subset, f)
			}
		}
		subset = append(subset, Extract(LangPython, "zz_extra.py", []byte("def extra_fn():\n    pass\n")))
		after := idsByKey(Resolve("repo", subset, nil))
		for k, id := range base {
			if len(k) > len(files[keep].Path) && k[:len(files[keep].Path)+1] == files[keep].Path+"|" {
				if after[k] != id {
					t.Fatalf("%s: id changed from %s to %q after other files changed", k, id, after[k])
				}
			}
		}

		// Permuting the files does not change any id.
		perm := rapid.Permutation(files).Draw(t, "perm")
		if got := idsByKey(Resolve("repo", perm, nil)); fmt.Sprint(idsSortedKV(got)) != fmt.Sprint(idsSortedKV(base)) {
			t.Fatalf("ids depend on file order")
		}

		// Moving symbols within their files (blank lines) leaves ids unchanged.
		shifted := idsByKey(Resolve("repo", idsExtractRepo(t, r, "\n\n\n"), nil))
		if fmt.Sprint(idsSortedKV(shifted)) != fmt.Sprint(idsSortedKV(base)) {
			t.Fatalf("ids depend on line numbers")
		}

		// A different repository id gives a disjoint set of ids.
		other := idsByKey(Resolve("repo-2", files, nil))
		for k, id := range other {
			if seen[id] != "" {
				t.Fatalf("%s: id %s reused across repositories", k, id)
			}
		}
	})
}

func idsSortedKV(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
