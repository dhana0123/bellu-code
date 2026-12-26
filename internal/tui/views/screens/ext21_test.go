package screens

import (
	"errors"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Requirements 21.108 and 21.111: the splash and the Error_Screen fill the
// terminal exactly at every size, including very small ones.
func TestExt21ScreensFillEverySize(t *testing.T) {
	for _, sz := range [][2]int{{20, 6}, {40, 10}, {80, 24}, {120, 40}, {200, 60}} {
		w, h := sz[0], sz[1]
		var s Splash
		s.OnDelay(t0)
		c := newCrash()
		for name, rows := range map[string][]string{
			"splash": SplashLines(w, h, PainterFor("dark"), &s, "⠋"),
			"crash":  c.Render(w, h),
		} {
			if len(rows) != h {
				t.Errorf("%s %dx%d: %d rows", name, w, h, len(rows))
			}
			for i, r := range rows {
				if render.Width(r) != w {
					t.Errorf("%s %dx%d: row %d is %d wide", name, w, h, i, render.Width(r))
				}
			}
		}
	}
}

// Requirement 21.114: each failure lists request, status, message, Core
// version and time.
func TestExt21DiagnosticsListsEveryFailure(t *testing.T) {
	list := []Failure{
		FailureFromError("GET", "/api/skill", errors.New("no route"), "1.4.0", t0),
		FailureFromError("GET", "/api/mcp", errors.New("refused"), "1.4.0", t0),
	}
	text := plain(NewDiagnostics(list, PainterFor("dark")).Render(70, 30))
	for _, want := range []string{"GET /api/skill", "GET /api/mcp", "no route", "refused", "1.4.0", "2025-01-01"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
		}
	}
}
