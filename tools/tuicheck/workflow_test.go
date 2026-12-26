package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Validates: Requirements 18.7, 19.9.
func TestTUIWorkflowContents(t *testing.T) {
	path := filepath.Join("..", "..", ".github", "workflows", "tui.yml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read workflow: %v", err)
	}
	var wf struct {
		On   map[string]any `yaml:"on"`
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("parse workflow: %v", err)
	}
	if _, ok := wf.On["pull_request"]; !ok {
		t.Error("workflow does not trigger on pull_request")
	}
	job, ok := wf.Jobs["tui"]
	if !ok {
		t.Fatal("job \"tui\" is missing")
	}
	hasRun := func(want string) bool {
		for _, s := range job.Steps {
			for _, line := range strings.Split(s.Run, "\n") {
				if strings.TrimSpace(line) == want {
					return true
				}
			}
		}
		return false
	}
	for _, want := range []string{
		"go run ./tools/tuicheck forbidden --mode=full",
		"go run ./tools/tuicheck parity",
		"go test ./internal/tui/... ./cmd/bellu/...",
	} {
		if !hasRun(want) {
			t.Errorf("no step runs %q", want)
		}
	}
	if !strings.Contains(string(raw), "# REQUIRED STATUS CHECK:") {
		t.Error("required-check marker comment is missing")
	}
}
