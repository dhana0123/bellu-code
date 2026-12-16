package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Forbidden strings are assembled so this file passes its own check.
var (
	pGraph = "graph" + "ify"
	pOC    = "open" + "code"
	pOCEnv = "OPEN" + "CODE_"
	pGH    = "github.com/anomaly" + "co/open" + "code"
	pRef   = "/home/ubuntu/" + "belluc" + "ode"
)

// Which rule set a token belongs to decides which paths are exempt from it.
const (
	kindCore = iota
	kindGraph
	kindRef
)

var pTokens = []struct {
	text string
	kind int
}{
	{pOC, kindCore}, {pOCEnv, kindCore}, {pGH, kindCore},
	{pGraph, kindGraph}, {pRef, kindRef},
}

const pFiller = "xyz 12-"

// piece is one token written into a path or a line, as written (case varied).
type piece struct {
	written string
	kind    int
}

// genText draws filler text with tokens at random positions. Tokens are
// always separated by filler, which cannot form or extend a match.
func genText(t *rapid.T, label string) (string, []piece) {
	var sb strings.Builder
	var found []piece
	n := rapid.IntRange(0, 3).Draw(t, label+"-n")
	for i := 0; i < n; i++ {
		sb.WriteString(rapid.StringOfN(rapid.RuneFrom([]rune(pFiller)), 1, 4, -1).Draw(t, label+"-fill"))
		tok := pTokens[rapid.IntRange(0, len(pTokens)-1).Draw(t, label+"-tok")]
		flips := rapid.SliceOfN(rapid.Bool(), len(tok.text), len(tok.text)).Draw(t, label+"-case")
		w := []byte(tok.text)
		for j, up := range flips {
			if up {
				w[j] = byte(strings.ToUpper(string(w[j]))[0])
			} else {
				w[j] = byte(strings.ToLower(string(w[j]))[0])
			}
		}
		sb.Write(w)
		found = append(found, piece{string(w), tok.kind})
	}
	sb.WriteString(rapid.StringOfN(rapid.RuneFrom([]rune(pFiller)), 0, 3, -1).Draw(t, label+"-tail"))
	return sb.String(), found
}

type genFile struct {
	path      string
	content   []byte
	pathToks  []piece
	lineToks  [][]piece // per line, in order
	undecoded bool
}

const (
	pLegacyExempt = "internal/legacyvalues/legacyvalues.go"
	pDepList      = "tools/namecheck/reference-deps.txt"
)

// exemptFrom reports whether path is outside the scan of the given token kind.
func exemptFrom(path string, kind int) bool {
	switch kind {
	case kindCore:
		for _, e := range ExemptPaths {
			if e == path {
				return true
			}
		}
	case kindGraph:
		return path == pLegacyExempt
	}
	return false
}

func genContent(t *rapid.T, label string) ([]byte, [][]piece) {
	nl := rapid.IntRange(0, 4).Draw(t, label+"-lines")
	var lines []string
	var toks [][]piece
	for i := 0; i < nl; i++ {
		text, ps := genText(t, fmt.Sprintf("%s-line%d", label, i))
		lines = append(lines, text)
		toks = append(toks, ps)
	}
	return []byte(strings.Join(lines, "\n")), toks
}

// genTree builds the tracked tree: the generated files plus the fixed files
// the other checks need (one go.mod, an empty dependency list).
func genTree(t *rapid.T) []genFile {
	var files []genFile
	n := rapid.IntRange(0, 6).Draw(t, "files")
	for i := 0; i < n; i++ {
		label := fmt.Sprintf("f%d", i)
		ptext, ptoks := genText(t, label+"-path")
		g := genFile{path: fmt.Sprintf("f%d-%s", i, ptext), pathToks: ptoks}
		g.content, g.lineToks = genContent(t, label)
		if rapid.Bool().Draw(t, label+"-undecodable") {
			g.undecoded = true
			g.content = append([]byte{0xff, 0xfe}, g.content...)
		}
		files = append(files, g)
	}
	for _, p := range []string{pLegacyExempt, "docs/dependency-report.md", "tools/namecheck/patterns.go"} {
		g := genFile{path: p}
		g.content, g.lineToks = genContent(t, "exempt-"+p)
		files = append(files, g)
	}
	return files
}

// modelReport is what a plain reading of the requirements expects.
func modelReport(files []genFile) (matches, skipped []string, exempt []string, scanned int) {
	for _, f := range files {
		for _, k := range []int{kindCore, kindGraph, kindRef} {
			if !exemptFrom(f.path, k) {
				for _, p := range f.pathToks {
					if p.kind == k {
						matches = append(matches, Match{Path: f.path, Matched: p.written}.String())
					}
				}
				if f.undecoded {
					continue
				}
				for i, ps := range f.lineToks {
					for _, p := range ps {
						if p.kind == k {
							matches = append(matches, Match{Path: f.path, Line: i + 1, Matched: p.written}.String())
						}
					}
				}
			}
		}
		if exemptFrom(f.path, kindCore) {
			exempt = append(exempt, f.path)
			continue
		}
		scanned++
		if f.undecoded {
			skipped = append(skipped, f.path)
		}
	}
	exempt = append(exempt, pDepList)
	scanned++ // the fixed go.mod written by writeTree
	sort.Strings(matches)
	sort.Strings(skipped)
	sort.Strings(exempt)
	return
}

// writeTree materialises the tree as a git work tree with tracked files.
func writeTree(t *rapid.T, files []genFile) string {
	root, err := os.MkdirTemp("", "namecheck-prop-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	put := func(rel string, data []byte) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		put(f.path, f.content)
	}
	put("go.mod", []byte("module example.test/x\n"))
	put(pDepList, []byte("# none\n"))
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

// section splits the CLI report into match lines, exempt, skipped and the
// scanned count.
func parseOutput(out string) (matches, exempt, skipped []string, scanned int) {
	var cur *[]string = &matches
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "exempt ("):
			cur = &exempt
		case strings.HasPrefix(l, "skipped ("):
			cur = &skipped
		case strings.HasPrefix(l, "scanned: "):
			fmt.Sscanf(l, "scanned: %d files", &scanned)
			cur = nil
		case l == "namecheck OK" || strings.HasPrefix(l, "FAIL: "):
			cur = nil
		case cur != nil:
			*cur = append(*cur, strings.TrimPrefix(l, "  "))
		}
	}
	sort.Strings(matches)
	sort.Strings(exempt)
	sort.Strings(skipped)
	return
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Feature: bellu-code-clean-rebuild, Property 29: Name_Check matches a model
//
// **Validates: Requirements 2.1, 2.2, 2.9, 2.10, 1.5, 14.18**
func TestProperty29NameCheckMatchesModel(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	rapid.Check(t, func(t *rapid.T) {
		files := genTree(t)
		root := writeTree(t, files)
		wantMatches, wantSkipped, wantExempt, wantScanned := modelReport(files)

		var stdout, stderr bytes.Buffer
		code := run([]string{"-root", root}, &stdout, &stderr)

		gotMatches, gotExempt, gotSkipped, gotScanned := parseOutput(stdout.String())
		if !eq(gotMatches, wantMatches) {
			t.Fatalf("matches differ\n got: %q\nwant: %q", gotMatches, wantMatches)
		}
		if !eq(gotSkipped, wantSkipped) {
			t.Fatalf("skipped differ\n got: %q\nwant: %q", gotSkipped, wantSkipped)
		}
		if !eq(gotExempt, wantExempt) {
			t.Fatalf("exempt differ\n got: %q\nwant: %q", gotExempt, wantExempt)
		}
		if gotScanned != wantScanned {
			t.Fatalf("scanned = %d, want %d", gotScanned, wantScanned)
		}
		wantCode := 0
		if len(wantMatches) > 0 {
			wantCode = 1
		}
		if code != wantCode {
			t.Fatalf("exit code = %d, want %d\n%s%s", code, wantCode, stdout.String(), stderr.String())
		}
	})
}

// A file that holds a match and other text must not leak the other text.
func TestReportHasNoLineContent(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "secret-context "+strings.ToUpper(pOC)+" more-context\n")
	write(t, root, "go.mod", "module example.test/x\n")
	write(t, root, pDepList, "# none\n")
	write(t, root, "docs/dependency-report.md", "x\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-root", root}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, stdout.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "a.txt:1: "+strings.ToUpper(pOC)+"\n") || strings.Contains(out, "context") {
		t.Fatalf("unexpected report:\n%s", out)
	}
}
