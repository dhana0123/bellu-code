// Package verify holds the AI verification stage of the code scanner.
package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/secretscan"
)

// MaxResultBytes is the largest tool result returned to the Verifier_Agent.
const MaxResultBytes = 8192

// ErrPathRefused is the error text returned for a path outside the
// Repository_Target or for a credential file.
const ErrPathRefused = "path refused"

const (
	defaultMaxMatches = 50
	hardMaxMatches    = 1000
	maxPatternLen     = 1000
)

// ToolResult is the outcome of one tool call. On error, Content is empty.
type ToolResult struct {
	Content   string
	Error     string
	Truncated bool
}

// Toolset is the read-only Verifier_Toolset, confined to one Repository_Target.
// It has no tool that writes a file, starts a process or uses the network.
type Toolset struct{ root string }

// NewToolset resolves root to its real path.
func NewToolset(root string) (Toolset, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Toolset{}, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Toolset{}, err
	}
	st, err := os.Stat(real)
	if err != nil {
		return Toolset{}, err
	}
	if !st.IsDir() {
		return Toolset{}, errors.New("repository target is not a directory")
	}
	return Toolset{root: real}, nil
}

var (
	engOnce sync.Once
	eng     *secretscan.Engine
)

func engine() *secretscan.Engine {
	engOnce.Do(func() { eng, _ = secretscan.New(secretscan.Options{}) })
	return eng
}

// credentialName reports whether a base name is a well-known credential file.
func credentialName(base string) bool {
	b := strings.ToLower(base)
	switch {
	case b == ".env", strings.HasPrefix(b, ".env."), strings.HasSuffix(b, ".env"):
		return b != ".env.example" && b != ".env.sample" && b != ".env.template"
	case b == ".netrc", b == ".npmrc", b == ".pypirc", b == ".htpasswd", b == ".git-credentials",
		b == "credentials", b == "credentials.json", b == "secrets.json", b == "secrets.yaml", b == "secrets.yml",
		b == "id_rsa", b == "id_dsa", b == "id_ecdsa", b == "id_ed25519", b == "terraform.tfstate":
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".ppk", ".kdbx"} {
		if strings.HasSuffix(b, ext) {
			return true
		}
	}
	return false
}

// credentialContent reports whether the secret scanner detects a secret in
// the file content. An unavailable engine counts as a detection (fail closed).
func credentialContent(name string, content []byte) bool {
	e := engine()
	if e == nil {
		return true
	}
	return len(e.ScanContent(context.Background(), name, content)) > 0
}

func refused() (ToolResult, error) { return ToolResult{Error: ErrPathRefused}, nil }

func failed(msg string) (ToolResult, error) { return ToolResult{Error: msg}, nil }

// resolve applies the path guard: the real path must exist, lie inside the
// root's real path, and have no credential file name. It opens nothing.
func (t Toolset) resolve(p string) (string, bool) {
	if t.root == "" || strings.ContainsRune(p, 0) {
		return "", false
	}
	if p == "" {
		p = "."
	}
	cand := p
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(t.root, cand)
	}
	real, err := filepath.EvalSymlinks(cand)
	if err != nil || !t.contains(real) {
		return "", false
	}
	if credentialName(filepath.Base(real)) || credentialName(filepath.Base(cand)) {
		return "", false
	}
	return real, true
}

func (t Toolset) contains(real string) bool {
	rel, err := filepath.Rel(t.root, real)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

func truncate(s string) ToolResult {
	if len(s) <= MaxResultBytes {
		return ToolResult{Content: s}
	}
	n := MaxResultBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return ToolResult{Content: s[:n], Truncated: true}
}

// readText reads a regular, non-binary file of at most secretscan.MaxFileSize
// bytes whose content the secret scanner does not flag.
func readText(real string) ([]byte, string) {
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() {
		return nil, "not a regular file"
	}
	if st.Size() > secretscan.MaxFileSize {
		return nil, "file too large"
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return nil, "unreadable file"
	}
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, "binary file"
	}
	if credentialContent(filepath.Base(real), b) {
		return nil, ErrPathRefused
	}
	return b, ""
}

// ReadLines returns lines start..end (1-based, inclusive) of a file.
func (t Toolset) ReadLines(path string, start, end int) (ToolResult, error) {
	real, ok := t.resolve(path)
	if !ok {
		return refused()
	}
	if start < 1 || end < start {
		return failed("invalid line range")
	}
	b, msg := readText(real)
	if msg == ErrPathRefused {
		return refused()
	}
	if msg != "" {
		return failed(msg)
	}
	lines := strings.Split(string(b), "\n")
	if start > len(lines) {
		return failed("line range beyond end of file")
	}
	if end > len(lines) {
		end = len(lines)
	}
	var sb strings.Builder
	for i := start; i <= end; i++ {
		fmt.Fprintf(&sb, "%d: %s\n", i, strings.TrimRight(lines[i-1], "\r"))
		if sb.Len() > MaxResultBytes {
			break
		}
	}
	return truncate(sb.String()), nil
}

// Grep searches the Repository_Target for an RE2 regular expression.
func (t Toolset) Grep(pattern string, maxMatches int) (ToolResult, error) {
	if len(pattern) == 0 || len(pattern) > maxPatternLen {
		return failed("invalid pattern")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return failed("invalid pattern")
	}
	if maxMatches <= 0 {
		maxMatches = defaultMaxMatches
	}
	if maxMatches > hardMaxMatches {
		maxMatches = hardMaxMatches
	}
	if t.root == "" {
		return refused()
	}
	var sb strings.Builder
	n := 0
	errDone := errors.New("done")
	_ = filepath.WalkDir(t.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != t.root && secretscan.DefaultSkipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || credentialName(d.Name()) {
			return nil
		}
		real, ok := t.resolve(p)
		if !ok {
			return nil
		}
		b, msg := readText(real)
		if msg != "" {
			return nil
		}
		rel, _ := filepath.Rel(t.root, real)
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) {
				fmt.Fprintf(&sb, "%s:%d: %s\n", filepath.ToSlash(rel), i+1, strings.TrimRight(line, "\r"))
				n++
				if n >= maxMatches || sb.Len() > MaxResultBytes {
					return errDone
				}
			}
		}
		return nil
	})
	return truncate(sb.String()), nil
}

// ListDir lists a directory; directories carry a trailing "/".
func (t Toolset) ListDir(path string) (ToolResult, error) {
	real, ok := t.resolve(path)
	if !ok {
		return refused()
	}
	ents, err := os.ReadDir(real)
	if err != nil {
		return failed("not a readable directory")
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if credentialName(e.Name()) {
			continue
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return truncate(strings.Join(names, "\n")), nil
}
