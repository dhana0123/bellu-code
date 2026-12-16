package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Forbidden strings are assembled so this file passes its own check.
var (
	tGraph = "graph" + "ify"
	tOC    = "open" + "code"
	tRef   = "/home/ubuntu/" + "bellucode"
	tDir   = "belluc" + "ode"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lines(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.String())
	}
	return out
}

func hasLine(ms []Match, want string) bool {
	for _, l := range lines(ms) {
		if l == want {
			return true
		}
	}
	return false
}

func TestLegacyCodeGraphRule(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "x\n// uses "+strings.ToUpper(tGraph)+"\n")
	write(t, root, "internal/legacyvalues/legacyvalues.go", tGraph+"_extracted\n")
	write(t, root, "docs/"+tGraph+".md", "clean\n")
	files := []string{"a.go", "internal/legacyvalues/legacyvalues.go", "docs/" + tGraph + ".md"}
	ms, err := CheckLegacyCodeGraph(root, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || !hasLine(ms, "a.go:2: "+strings.ToUpper(tGraph)) ||
		!hasLine(ms, "docs/"+tGraph+".md:path: "+tGraph) {
		t.Fatalf("got %v", lines(ms))
	}
}

func TestReferencePathRule(t *testing.T) {
	root := filepath.Join(t.TempDir(), "next")
	write(t, root, "abs.txt", "cd "+tRef+"/x\n")
	write(t, root, "rel.sh", "ok\nsource ../../"+tDir+"/script\n")
	write(t, root, "near.sh", "../"+tDir+"-other/x and ../"+tDir+"s\n")
	write(t, root, "end.sh", "cp ../"+tDir+"\n")
	outside := filepath.Join(filepath.Dir(root), tDir)
	write(t, filepath.Dir(root), tDir+"/f.txt", "x")
	if err := os.Symlink(filepath.Join(outside, "f.txt"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../"+tDir+"/f.txt", filepath.Join(root, "rlink")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "inner.txt", "x")
	if err := os.Symlink("inner.txt", filepath.Join(root, "okink")); err != nil {
		t.Fatal(err)
	}
	files := []string{"abs.txt", "rel.sh", "near.sh", "end.sh", "link", "rlink", "okink", "inner.txt"}
	ms, err := CheckReferencePaths(root, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"abs.txt:1: " + tRef,
		"rel.sh:2: ../../" + tDir + "/",
		"end.sh:1: ../" + tDir,
	} {
		if !hasLine(ms, want) {
			t.Errorf("missing %q in %v", want, lines(ms))
		}
	}
	var links, other int
	for _, m := range ms {
		switch m.Path {
		case "link", "rlink":
			if m.Line == 0 {
				links++
			}
		case "okink", "near.sh", "inner.txt":
			other++
		}
	}
	if links != 2 || other != 0 {
		t.Errorf("links=%d other=%d: %v", links, other, lines(ms))
	}
}

func TestManifestNameRule(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", "{\n \"dependencies\": {\n  \"@"+tOC+"-ai/sdk\": \"1\",\n  \"ok\": \"1\"\n }\n}\n")
	write(t, root, "go.mod", "module m\nrequire github.com/x/"+tOC+" v1\n")
	write(t, root, "notes.txt", tOC+"\n")
	ms, _ := CheckManifestNames(root, []string{"package.json", "go.mod", "notes.txt"})
	if len(ms) != 2 || !hasLine(ms, "package.json:3: @"+tOC+"-ai/sdk") ||
		!hasLine(ms, "go.mod:2: github.com/x/"+tOC) {
		t.Fatalf("got %v", lines(ms))
	}
}

func TestPackageNameRule(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"@bellucode/root"}`)
	write(t, root, "a/package.json", "{\n\"name\": \"other\"\n}")
	write(t, root, "b/package.json", `{}`)
	write(t, root, "c/package.json", `{`)
	write(t, root, "testdata/x/package.json", `{"name":"other"}`)
	write(t, root, "pkg/fixtures/package.json", `{}`)
	write(t, root, "pkg/fixture/package.json", `{`)
	ms, _ := CheckPackageNames(root, []string{"package.json", "a/package.json", "b/package.json", "c/package.json",
		"testdata/x/package.json", "pkg/fixtures/package.json", "pkg/fixture/package.json"})
	if len(ms) != 3 || ms[0].Path != "a/package.json" || ms[0].Line != 2 {
		t.Fatalf("got %v", lines(ms))
	}
}

func TestPackageURLRule(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"@bellucode/r","repository":{"type":"git","url":"git+https://github.com/dhana0123/bellu-code.git"},"homepage":"https://belluai.com/","docs":"https://docs.belluai.com"}`)
	write(t, root, "p/package.json", `{"repository":"https://example.com/x","homepage":"https://belluai.com"}`)
	ms, _ := CheckPackageURLs(root, []string{"package.json", "p/package.json"})
	if len(ms) != 1 || ms[0].Path != "p/package.json" || !strings.Contains(ms[0].Matched, "repository") {
		t.Fatalf("got %v", lines(ms))
	}
	write(t, root, "package.json", `{"name":"@bellucode/r"}`)
	ms, _ = CheckPackageURLs(root, []string{"package.json"})
	if len(ms) != 2 {
		t.Fatalf("missing root fields: %v", lines(ms))
	}
}

func TestSingleGoModRule(t *testing.T) {
	cases := []struct {
		files []string
		want  int
	}{
		{[]string{"go.mod"}, 0},
		{nil, 1},
		{[]string{"go.mod", "x/go.mod"}, 2},
		{[]string{"go.mod", "a/testdata/go.mod", "b/fixtures/go.mod", "c/fixture/go.mod"}, 0},
		{[]string{"testdata/go.mod"}, 1},
	}
	for _, c := range cases {
		ms, _ := CheckSingleGoMod("", c.files)
		if len(ms) != c.want {
			t.Errorf("%v: got %v", c.files, lines(ms))
		}
	}
}

func TestRulesFileIsClean(t *testing.T) {
	rep, err := Scan(".", []string{"rules.go", "rules_test.go"}, CoreRules, nil)
	if err != nil || len(rep.Matches) != 0 {
		t.Fatalf("%v %v", err, rep.Matches)
	}
	ms, _ := CheckLegacyCodeGraph(".", []string{"rules.go", "rules_test.go"})
	ms2, _ := CheckReferencePaths(".", []string{"rules.go", "rules_test.go"})
	if len(ms)+len(ms2) != 0 {
		t.Fatalf("%v %v", ms, ms2)
	}
}
