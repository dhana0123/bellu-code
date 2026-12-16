package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

type echo struct{}

func (echo) Name() string        { return "echo" }
func (echo) Description() string { return "echo" }
func (echo) InputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:       "object",
		Properties: map[string]*jsonschema.Schema{"text": {Type: "string"}},
		Required:   []string{"text"},
	}
}
func (echo) Target(json.RawMessage) (Target, error) { return Target{}, nil }
func (echo) Run(_ context.Context, c Call) (Result, error) {
	return Result{Text: string(c.Input)}, nil
}

func TestInvokeValidatesInput(t *testing.T) {
	res, err := Invoke(context.Background(), echo{}, Call{Input: json.RawMessage(`{"text":1}`)})
	if err != nil || !res.IsError || !strings.Contains(res.Text, "invalid arguments") {
		t.Fatalf("got %+v, %v", res, err)
	}
	res, _ = Invoke(context.Background(), echo{}, Call{Input: json.RawMessage(`{}`)})
	if !res.IsError {
		t.Fatalf("missing required field accepted: %+v", res)
	}
	res, _ = Invoke(context.Background(), echo{}, Call{Input: json.RawMessage(`{"text":"x"}`)})
	if res.IsError {
		t.Fatalf("valid input rejected: %+v", res)
	}
}

func TestPathsResolve(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	root := filepath.Join(base, "proj")
	extra := filepath.Join(base, "extra")
	other := filepath.Join(base, "other")
	for _, d := range []string{root, extra, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	p, err := NewPaths(root, []string{extra})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		in      string
		outside bool
	}{
		{"a/b/new.txt", false},
		{"../other/x", true},
		{filepath.Join(extra, "n.txt"), false},
		{"link/new.txt", true},
		{"a/../../proj/x", false},
	}
	for _, c := range cases {
		_, out, err := p.Resolve(c.in)
		if err != nil || out != c.outside {
			t.Errorf("%s: outside=%v err=%v, want outside=%v", c.in, out, err, c.outside)
		}
	}
	got, _, _ := p.Resolve("link/new.txt")
	if got != filepath.Join(other, "new.txt") {
		t.Errorf("symlinked new file resolved to %s", got)
	}
}
