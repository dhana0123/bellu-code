package main

import (
	"runtime"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Windows consoles set no TERM and draw 24-bit color; elsewhere an empty TERM
// stays at 16 colors.
func TestTUIDepthWithoutTERM(t *testing.T) {
	got := tuiDepth(func(string) string { return "" })
	want := theme.Color16
	if runtime.GOOS == "windows" {
		want = theme.Truecolor
	}
	if got != want {
		t.Fatalf("depth %v, want %v", got, want)
	}
	env := map[string]string{"COLORTERM": "truecolor"}
	if d := tuiDepth(func(k string) string { return env[k] }); d != theme.Truecolor {
		t.Fatalf("COLORTERM=truecolor gives %v", d)
	}
}
