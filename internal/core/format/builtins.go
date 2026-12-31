package format

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/proc"
)

// Probe is what built-in detection uses to look at the machine. Tests set
// both fields; a nil field uses the real system.
type Probe struct {
	// LookPath finds an executable on PATH, like exec.LookPath.
	LookPath func(name string) (string, error)
	// Output runs argv in dir and returns its stdout; it fails when the
	// command cannot start or exits non-zero.
	Output func(dir string, argv []string) ([]byte, error)
}

// probeTimeout bounds one detection command such as `uv format --help`.
const probeTimeout = 5 * time.Second

func (p Probe) find(name string) string {
	look := p.LookPath
	if look == nil {
		look = exec.LookPath
	}
	path, err := look(name)
	if err != nil {
		return ""
	}
	return path
}

func (p Probe) output(dir string, argv []string) ([]byte, bool) {
	run := p.Output
	if run == nil {
		run = func(dir string, argv []string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
			cmd.Dir = dir
			proc.Hide(cmd)
			return cmd.Output()
		}
	}
	out, err := run(dir, argv)
	return out, err == nil
}

// exists reports whether name is a file or folder directly under root.
func exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}

// readText returns the file root/name, or "" when it cannot be read.
func readText(root, name string) string {
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		return ""
	}
	return string(b)
}

// jsonHasKey reports whether the JSON object in root/file has key inside
// one of the object fields.
func jsonHasKey(root, file, key string, fields ...string) bool {
	var doc map[string]json.RawMessage
	if json.Unmarshal([]byte(readText(root, file)), &doc) != nil {
		return false
	}
	for _, field := range fields {
		var inner map[string]json.RawMessage
		if json.Unmarshal(doc[field], &inner) == nil {
			if _, ok := inner[key]; ok {
				return true
			}
		}
	}
	return false
}

// nodeTool finds a tool installed in the project's node_modules, then on PATH.
func (p Probe) nodeTool(root, name string) string {
	local := filepath.Join(root, "node_modules", ".bin", name)
	if info, err := os.Stat(local); err == nil && !info.IsDir() {
		return local
	}
	return p.find(name)
}

// Extension lists shared by several built-ins.
var (
	webFiles = []string{
		".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts",
		".html", ".htm", ".css", ".scss", ".sass", ".less", ".vue", ".svelte",
		".json", ".jsonc", ".yaml", ".yml", ".toml", ".xml", ".md", ".mdx", ".graphql", ".gql",
	}
	scriptFiles = []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"}
	cFamily     = []string{".c", ".cc", ".cpp", ".cxx", ".c++", ".h", ".hh", ".hpp", ".hxx", ".h++", ".ino", ".C", ".H"}
	pythonFiles = []string{".py", ".pyi"}
	rubyFiles   = []string{".rb", ".rake", ".gemspec", ".ru"}
)

// Builtins returns the 26 built-in formatters in their fixed order. Each one
// is available only when its executable is found and, for those that need
// it, when the project at root has the marker file or dependency.
func Builtins(p Probe) []Formatter {
	// onPath is a formatter that needs only its executable.
	onPath := func(name string, exts []string, args ...string) Formatter {
		return Formatter{Name: name, Extensions: exts, Detect: func(string) []string {
			if bin := p.find(name); bin != "" {
				return append([]string{bin}, args...)
			}
			return nil
		}}
	}
	// withMarker needs its executable and the marker file in the project.
	withMarker := func(name, marker string, exts []string, args ...string) Formatter {
		return Formatter{Name: name, Extensions: exts, Detect: func(root string) []string {
			if !exists(root, marker) {
				return nil
			}
			if bin := p.find(name); bin != "" {
				return append([]string{bin}, args...)
			}
			return nil
		}}
	}
	// npmDependency needs the package listed in package.json and its tool.
	npmDependency := func(name string, exts []string, args ...string) Formatter {
		return Formatter{Name: name, Extensions: exts, Detect: func(root string) []string {
			if !jsonHasKey(root, "package.json", name, "dependencies", "devDependencies") {
				return nil
			}
			if bin := p.nodeTool(root, name); bin != "" {
				return append([]string{bin}, args...)
			}
			return nil
		}}
	}

	biome := Formatter{Name: "biome", Extensions: webFiles, Detect: func(root string) []string {
		if !exists(root, "biome.json") && !exists(root, "biome.jsonc") {
			return nil
		}
		if bin := p.nodeTool(root, "biome"); bin != "" {
			return []string{bin, "format", "--write", FileToken}
		}
		return nil
	}}

	// ruff runs when the project configures it or lists it as a dependency.
	ruff := Formatter{Name: "ruff", Extensions: pythonFiles, Detect: func(root string) []string {
		bin := p.find("ruff")
		if bin == "" {
			return nil
		}
		configured := exists(root, "ruff.toml") || exists(root, ".ruff.toml") ||
			strings.Contains(readText(root, "pyproject.toml"), "[tool.ruff")
		if !configured {
			for _, deps := range []string{"requirements.txt", "pyproject.toml", "Pipfile"} {
				if strings.Contains(readText(root, deps), "ruff") {
					configured = true
					break
				}
			}
		}
		if !configured {
			return nil
		}
		return []string{bin, "format", FileToken}
	}}

	// air is the R formatter; another tool of the same name exists, so its
	// help text must name R.
	air := Formatter{Name: "air", Extensions: []string{".R"}, Detect: func(root string) []string {
		bin := p.find("air")
		if bin == "" {
			return nil
		}
		out, ok := p.output(root, []string{bin, "--help"})
		first, _, _ := bytes.Cut(out, []byte("\n"))
		if !ok || !bytes.Contains(first, []byte("R language")) || !bytes.Contains(first, []byte("formatter")) {
			return nil
		}
		return []string{bin, "format", FileToken}
	}}

	// uv has a format command only in recent versions.
	uv := Formatter{Name: "uv", Extensions: pythonFiles, Detect: func(root string) []string {
		bin := p.find("uv")
		if bin == "" {
			return nil
		}
		if _, ok := p.output(root, []string{bin, "format", "--help"}); !ok {
			return nil
		}
		return []string{bin, "format", "--", FileToken}
	}}

	// pint is installed per project by composer.
	pint := Formatter{Name: "pint", Extensions: []string{".php"}, Detect: func(root string) []string {
		if !jsonHasKey(root, "composer.json", "laravel/pint", "require", "require-dev") {
			return nil
		}
		bin := filepath.Join(root, "vendor", "bin", "pint")
		if !exists(root, filepath.Join("vendor", "bin", "pint")) {
			return nil
		}
		return []string{bin, FileToken}
	}}

	return []Formatter{
		onPath("gofmt", []string{".go"}, "-w", FileToken),
		onPath("mix", []string{".ex", ".exs", ".eex", ".heex", ".leex", ".neex", ".sface"}, "format", FileToken),
		npmDependency("oxfmt", scriptFiles, FileToken),
		npmDependency("prettier", webFiles, "--write", FileToken),
		biome,
		onPath("zig", []string{".zig", ".zon"}, "fmt", FileToken),
		withMarker("clang-format", ".clang-format", cFamily, "-i", FileToken),
		onPath("ktlint", []string{".kt", ".kts"}, "-F", FileToken),
		ruff,
		air,
		uv,
		onPath("rubocop", rubyFiles, "--autocorrect", FileToken),
		onPath("standardrb", rubyFiles, "--fix", FileToken),
		onPath("htmlbeautifier", []string{".erb", ".html.erb"}, FileToken),
		onPath("dart", []string{".dart"}, "format", FileToken),
		withMarker("ocamlformat", ".ocamlformat", []string{".ml", ".mli"}, "-i", FileToken),
		onPath("terraform", []string{".tf", ".tfvars"}, "fmt", FileToken),
		onPath("latexindent", []string{".tex"}, "-w", "-s", FileToken),
		onPath("gleam", []string{".gleam"}, "format", FileToken),
		onPath("shfmt", []string{".sh", ".bash"}, "-w", FileToken),
		onPath("nixfmt", []string{".nix"}, FileToken),
		onPath("rustfmt", []string{".rs"}, FileToken),
		pint,
		onPath("ormolu", []string{".hs"}, "-i", FileToken),
		onPath("cljfmt", []string{".clj", ".cljs", ".cljc", ".edn"}, "fix", "--quiet", FileToken),
		onPath("dfmt", []string{".d"}, "-i", FileToken),
	}
}
