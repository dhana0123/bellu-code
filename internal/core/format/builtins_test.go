package format

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

var builtinOrder = []string{
	"gofmt", "mix", "oxfmt", "prettier", "biome", "zig", "clang-format", "ktlint", "ruff", "air",
	"uv", "rubocop", "standardrb", "htmlbeautifier", "dart", "ocamlformat", "terraform", "latexindent",
	"gleam", "shfmt", "nixfmt", "rustfmt", "pint", "ormolu", "cljfmt", "dfmt",
}

// everywhere finds every executable in /usr/bin.
func everywhere(name string) (string, error) { return "/usr/bin/" + name, nil }

func nowhere(string) (string, error) { return "", errors.New("not found") }

func put(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func names(list []Formatter) []string {
	out := make([]string, len(list))
	for i, f := range list {
		out[i] = f.Name
	}
	return out
}

func byName(list []Formatter, name string) Formatter {
	for _, f := range list {
		if f.Name == name {
			return f
		}
	}
	return Formatter{}
}

func TestBuiltinsOrderAndShape(t *testing.T) {
	list := Builtins(Probe{LookPath: everywhere})
	if got := names(list); !slices.Equal(got, builtinOrder) {
		t.Fatalf("order\n got %v\nwant %v", got, builtinOrder)
	}
	for _, f := range list {
		if f.Detect == nil || f.Command != nil || len(f.Extensions) == 0 {
			t.Errorf("%s: built-ins detect their command and have extensions", f.Name)
		}
		for _, e := range f.Extensions {
			if !strings.HasPrefix(e, ".") {
				t.Errorf("%s: extension %q", f.Name, e)
			}
		}
	}
}

// With every executable present and an empty project, exactly the built-ins
// that need no project marker or extra check are available.
func TestDetectExecutableOnly(t *testing.T) {
	root := t.TempDir()
	failing := func(string, []string) ([]byte, error) { return nil, errors.New("exit 2") }
	got := names(Available(Builtins(Probe{LookPath: everywhere, Output: failing}), root))
	want := []string{
		"gofmt", "mix", "zig", "ktlint", "rubocop", "standardrb", "htmlbeautifier", "dart",
		"terraform", "latexindent", "gleam", "shfmt", "nixfmt", "rustfmt", "ormolu", "cljfmt", "dfmt",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("available\n got %v\nwant %v", got, want)
	}
	gofmt := byName(Builtins(Probe{LookPath: everywhere}), "gofmt")
	if argv := gofmt.Argv(root); !slices.Equal(argv, []string{"/usr/bin/gofmt", "-w", FileToken}) {
		t.Fatalf("gofmt argv %v", argv)
	}
}

func TestDetectNothingWithoutExecutables(t *testing.T) {
	if got := Available(Builtins(Probe{LookPath: nowhere}), t.TempDir()); len(got) != 0 {
		t.Fatalf("available without executables: %v", names(got))
	}
}

func TestDetectProjectMarkers(t *testing.T) {
	root := t.TempDir()
	put(t, root, ".clang-format", "BasedOnStyle: LLVM\n")
	put(t, root, ".ocamlformat", "")
	put(t, root, "package.json", `{"devDependencies":{"prettier":"^3"},"dependencies":{"oxfmt":"1"}}`)
	put(t, root, "node_modules/.bin/prettier", "")
	put(t, root, "biome.jsonc", "{}")
	put(t, root, "pyproject.toml", "[tool.ruff]\nline-length = 100\n")
	put(t, root, "composer.json", `{"require-dev":{"laravel/pint":"^1"}}`)
	put(t, root, "vendor/bin/pint", "")
	output := func(_ string, argv []string) ([]byte, error) {
		switch {
		case strings.HasSuffix(argv[0], "air"):
			return []byte("Air: An R language formatter and language server\n\nUsage: air"), nil
		case strings.HasSuffix(argv[0], "uv"):
			return []byte("Format Python code\n"), nil
		}
		return nil, errors.New("unexpected")
	}
	list := Builtins(Probe{LookPath: everywhere, Output: output})
	want := map[string][]string{
		"clang-format": {"/usr/bin/clang-format", "-i", FileToken},
		"ocamlformat":  {"/usr/bin/ocamlformat", "-i", FileToken},
		"prettier":     {filepath.Join(root, "node_modules", ".bin", "prettier"), "--write", FileToken},
		"oxfmt":        {"/usr/bin/oxfmt", FileToken},
		"biome":        {"/usr/bin/biome", "format", "--write", FileToken},
		"ruff":         {"/usr/bin/ruff", "format", FileToken},
		"air":          {"/usr/bin/air", "format", FileToken},
		"uv":           {"/usr/bin/uv", "format", "--", FileToken},
		"pint":         {filepath.Join(root, "vendor", "bin", "pint"), FileToken},
	}
	for name, argv := range want {
		if got := byName(list, name).Argv(root); !slices.Equal(got, argv) {
			t.Errorf("%s: argv %v, want %v", name, got, argv)
		}
	}
	if got := len(Available(list, root)); got != len(builtinOrder) {
		t.Errorf("available %d, want all %d", got, len(builtinOrder))
	}
}

func TestDetectRejectsLookalikes(t *testing.T) {
	root := t.TempDir()
	put(t, root, "package.json", `{"name":"prettier","scripts":{"oxfmt":"x"}}`)
	put(t, root, "pyproject.toml", "[project]\nname = \"demo\"\n")
	put(t, root, "composer.json", `{"require":{"laravel/framework":"^11"}}`)
	put(t, root, "vendor/bin/pint", "")
	otherAir := func(string, []string) ([]byte, error) { return []byte("Live reload for Go apps\n"), nil }
	list := Builtins(Probe{LookPath: everywhere, Output: otherAir})
	for _, name := range []string{"prettier", "oxfmt", "biome", "ruff", "air", "pint", "clang-format", "ocamlformat"} {
		if argv := byName(list, name).Argv(root); argv != nil {
			t.Errorf("%s: detected %v in a project that does not use it", name, argv)
		}
	}
}

func setting(t *testing.T, doc string) *config.Formatters {
	t.Helper()
	var f config.Formatters
	if err := f.UnmarshalJSON([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	return &f
}

func TestResolveOffAndDefaults(t *testing.T) {
	builtins := Builtins(Probe{LookPath: everywhere})
	if got := Resolve(nil, builtins); got != nil {
		t.Fatalf("unset: %v", names(got))
	}
	if got := Resolve(setting(t, "false"), builtins); got != nil {
		t.Fatalf("false: %v", names(got))
	}
	if got := names(Resolve(setting(t, "true"), builtins)); !slices.Equal(got, builtinOrder) {
		t.Fatalf("true: %v", got)
	}
	if got := names(Resolve(setting(t, "{}"), builtins)); !slices.Equal(got, builtinOrder) {
		t.Fatalf("empty object: %v", got)
	}
}

func TestResolveEntries(t *testing.T) {
	root := t.TempDir()
	builtins := Builtins(Probe{LookPath: everywhere})
	s := setting(t, `{
		"sqlfmt": {"command": ["sqlfmt", "$FILE"], "extensions": [".sql"], "environment": {"STYLE": "compact"}},
		"gofmt": {"disabled": true},
		"rustfmt": {"command": ["rustfmt", "--edition", "2024", "$FILE"]},
		"shfmt": {"extensions": [".sh"], "environment": {"SHFMT": "1"}},
		"nothing": {"extensions": [".x"]},
		"ghost": {"disabled": true}
	}`)
	list := Resolve(s, builtins)
	got := names(list)
	want := append(slices.Clone(builtinOrder[1:]), "sqlfmt")
	if !slices.Equal(got, want) {
		t.Fatalf("names\n got %v\nwant %v", got, want)
	}
	if rs := byName(list, "rustfmt"); rs.Detect != nil || !slices.Equal(rs.Argv(root), []string{"rustfmt", "--edition", "2024", FileToken}) ||
		!slices.Equal(rs.Extensions, []string{".rs"}) {
		t.Errorf("rustfmt override %+v", rs)
	}
	if sh := byName(list, "shfmt"); !slices.Equal(sh.Argv(root), []string{"/usr/bin/shfmt", "-w", FileToken}) ||
		!slices.Equal(sh.Extensions, []string{".sh"}) || sh.Environment["SHFMT"] != "1" {
		t.Errorf("shfmt override %+v", sh)
	}
	if sq := byName(list, "sqlfmt"); !slices.Equal(sq.Argv(root), []string{"sqlfmt", FileToken}) || sq.Environment["STYLE"] != "compact" {
		t.Errorf("sqlfmt %+v", sq)
	}
	// Resolve must not change the built-in list it was given.
	if byName(builtins, "shfmt").Environment != nil || len(byName(builtins, "shfmt").Extensions) != 2 {
		t.Error("built-ins modified")
	}
}
