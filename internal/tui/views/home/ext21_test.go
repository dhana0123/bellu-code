package home_test

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Requirement 21.147: a finished step is drawn in the success token and a
// pending step in text-weak.
func TestExt21SetupStepsUseSuccessAndTextWeak(t *testing.T) {
	h, _ := setupRig(t, app.SetupLoaded{Status: status(true, false, true, false, false)})
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	ok, _ := th.ColorAt(theme.Dark, "success", theme.Truecolor)
	weak, _ := th.ColorAt(theme.Dark, "text-weak", theme.Truecolor)
	var line string
	for _, l := range strings.Split(h.View(), "\n") {
		if strings.Contains(l, "Setup 2 of 3") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no setup line:\n%s", h.View())
	}
	done := render.FG(ok.R, ok.G, ok.B) + "[x] provider"
	pend := render.FG(weak.R, weak.G, weak.B) + "[ ] intel"
	if !strings.Contains(line, done) || !strings.Contains(line, pend) {
		t.Fatalf("step colors wrong: %q", line)
	}
}
