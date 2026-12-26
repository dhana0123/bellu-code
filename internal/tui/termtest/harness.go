package termtest

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

var update = flag.Bool("update", false, "rewrite golden frame files")

// Model is the minimal surface the harness needs. The root model adapts to it.
type Model interface {
	// Send delivers one message (key, resize, event, tick) and runs it to quiescence.
	Send(msg any)
	// View returns the current frame as a styled string (text, newlines, SGR).
	View() string
}

// Harness drives a Model without a PTY.
type Harness struct {
	M    Model
	W, H int
}

// New returns a Harness for a model displayed at w x h cells.
func New(m Model, w, h int) *Harness { return &Harness{M: m, W: w, H: h} }

// Send forwards messages to the model in order.
func (h *Harness) Send(msgs ...any) {
	for _, m := range msgs {
		h.M.Send(m)
	}
}

// Grid returns the current frame as a cell grid.
func (h *Harness) Grid() Grid { return ParseANSI(h.M.View(), h.W, h.H) }

// Compare returns nil when got equals want, else an error naming the test, size and
// the row and column (1-based) of the first differing cell.
func Compare(name string, want, got Grid) error {
	r, c, bad := FirstDiff(want, got)
	if !bad {
		return nil
	}
	if want.W != got.W || want.H != got.H {
		return fmt.Errorf("%s: size %dx%d: golden is %dx%d, frame is %dx%d",
			name, got.W, got.H, want.W, want.H, got.W, got.H)
	}
	return fmt.Errorf("%s: size %dx%d: first difference at row %d, column %d: want %q style %q, got %q style %q",
		name, got.W, got.H, r+1, c+1,
		want.Cells[r][c].Text, want.Cells[r][c].Style, got.Cells[r][c].Text, got.Cells[r][c].Style)
}

// TB is the subset of testing.TB used here.
type TB interface {
	Helper()
	Name() string
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

// Golden compares the harness frame with <dir>/<name>.frame. With -update it rewrites the file.
func Golden(t TB, dir, name string, g Grid) {
	t.Helper()
	path := filepath.Join(dir, name+".frame")
	if *update {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("%v", err)
		}
		if err := os.WriteFile(path, []byte(g.Encode()), 0o644); err != nil {
			t.Fatalf("%v", err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: size %dx%d: read golden: %v (run with -update)", t.Name(), g.W, g.H, err)
		return
	}
	want, err := DecodeGrid(string(raw))
	if err != nil {
		t.Fatalf("%s: size %dx%d: %v", t.Name(), g.W, g.H, err)
		return
	}
	if err := Compare(t.Name(), want, g); err != nil {
		t.Errorf("%v", err)
	}
}
