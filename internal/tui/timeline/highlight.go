package timeline

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// HighlightLangs lists the grammars the Web_App highlights, copied from the
// GRAMMARS table in web/packages/app/src/session/markdown/highlight.ts. A test
// compares this list with that file so the two cannot drift.
var HighlightLangs = []string{
	"typescript", "tsx", "javascript", "jsx", "json", "go", "python", "rust", "bash", "yaml",
	"html", "css", "sql", "diff", "markdown", "java", "c", "cpp", "toml", "jsonc", "json5",
	"jsonl", "hcl", "terraform", "docker", "ini", "properties", "dotenv", "xml", "php", "ruby",
	"kotlin", "swift", "csharp", "scala", "dart", "elixir", "lua", "make", "powershell",
	"graphql", "proto", "scss", "less", "vue", "svelte", "nginx",
}

// langAliases mirrors ALIASES in highlight.ts.
var langAliases = map[string]string{
	"ts": "typescript", "js": "javascript", "mjs": "javascript", "cjs": "javascript",
	"golang": "go", "py": "python", "rs": "rust", "sh": "bash", "shell": "bash", "zsh": "bash",
	"yml": "yaml", "md": "markdown", "c++": "cpp", "patch": "diff", "htm": "html",
	"svg": "xml", "xsd": "xml", "plist": "xml", "csproj": "xml", "tf": "terraform",
	"tfvars": "terraform", "dockerfile": "docker", "containerfile": "docker", "cfg": "ini",
	"conf": "ini", "env": "dotenv", "rb": "ruby", "gemspec": "ruby", "kt": "kotlin",
	"kts": "kotlin", "cs": "csharp", "ex": "elixir", "exs": "elixir", "ps1": "powershell",
	"gql": "graphql", "mk": "make", "makefile": "make", "h": "c", "hpp": "cpp", "cc": "cpp",
	"mts": "typescript", "cts": "typescript",
}

// chromaName maps a canonical grammar to the chroma lexer that tokenizes it,
// where the names differ.
var chromaName = map[string]string{
	"jsx": "react", "jsonc": "json", "json5": "json", "jsonl": "json", "dotenv": "bash",
	"docker": "docker", "proto": "protobuf", "vue": "html", "make": "make",
	"less": "css", "csharp": "c#", "cpp": "c++", "powershell": "powershell",
}

var supported = func() map[string]bool {
	m := make(map[string]bool, len(HighlightLangs))
	for _, l := range HighlightLangs {
		m[l] = true
	}
	return m
}()

// ResolveLang returns the canonical grammar name for a fence language, or ""
// when the Web_App does not highlight it.
func ResolveLang(lang string) string {
	key := strings.ToLower(strings.TrimSpace(lang))
	if a, ok := langAliases[key]; ok {
		key = a
	}
	if supported[key] {
		return key
	}
	return ""
}

func lexerFor(canonical string) chroma.Lexer {
	name := canonical
	if n, ok := chromaName[canonical]; ok {
		name = n
	}
	l := lexers.Get(name)
	if l == nil {
		return nil
	}
	return chroma.Coalesce(l)
}

// TokenFor maps a chroma token type to a syntax-* theme token. An empty
// result means the text uses the plain body color.
func TokenFor(t chroma.TokenType) theme.Token {
	switch t {
	case chroma.KeywordType, chroma.NameClass, chroma.NameFunction, chroma.NameNamespace,
		chroma.NameDecorator, chroma.NameException:
		return "syntax-type"
	case chroma.KeywordConstant, chroma.NameConstant, chroma.LiteralNumber:
		return "syntax-constant"
	case chroma.NameBuiltin, chroma.NameBuiltinPseudo, chroma.KeywordPseudo:
		return "syntax-primitive"
	case chroma.NameAttribute, chroma.NameProperty, chroma.NameTag, chroma.NameVariable:
		return "syntax-property"
	case chroma.GenericInserted:
		return "syntax-diff-add"
	case chroma.GenericDeleted:
		return "syntax-diff-delete"
	case chroma.GenericHeading, chroma.GenericSubheading:
		return "syntax-diff-unknown"
	case chroma.GenericError, chroma.Error:
		return "syntax-critical"
	}
	switch {
	case t.InCategory(chroma.Comment):
		return "syntax-comment"
	case t.InCategory(chroma.Keyword):
		return "syntax-keyword"
	case t.InCategory(chroma.LiteralString):
		return "syntax-string"
	case t.InCategory(chroma.LiteralNumber):
		return "syntax-constant"
	case t.InCategory(chroma.NameVariable):
		return "syntax-property"
	}
	return ""
}

// highlightCode tokenizes code and returns one run slice per source line.
// Unsupported or unknown languages come back as plain runs.
func highlightCode(code, lang string) [][]run {
	code = strings.TrimRight(code, "\n")
	var lexer chroma.Lexer
	if c := ResolveLang(lang); c != "" {
		lexer = lexerFor(c)
	}
	lines := [][]run{{}}
	add := func(text string, tok theme.Token) {
		parts := strings.Split(text, "\n")
		for i, p := range parts {
			if i > 0 {
				lines = append(lines, nil)
			}
			if p != "" {
				p = strings.ReplaceAll(p, "\t", "    ")
				lines[len(lines)-1] = append(lines[len(lines)-1], run{text: p, st: style{tok: tok}})
			}
		}
	}
	if lexer == nil {
		add(code, "")
		return lines
	}
	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		lines = [][]run{{}}
		add(code, "")
		return lines
	}
	for _, t := range it.Tokens() {
		add(t.Value, TokenFor(t.Type))
	}
	return lines
}
