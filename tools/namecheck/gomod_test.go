package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoModHasNoAnchoreModules guards the retirement of the legacy Syft and Grype adapters:
// neither go.mod nor go.sum may name a github.com/anchore/ module.
func TestGoModHasNoAnchoreModules(t *testing.T) {
	for _, name := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "github.com/anchore/") {
				t.Errorf("%s:%d references a retired module: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
