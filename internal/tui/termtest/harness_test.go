package termtest

import (
	"strings"
	"testing"
)

type echo struct{ s string }

func (e *echo) Send(m any)   { e.s += m.(string) }
func (e *echo) View() string { return "\x1b[1;31m" + e.s + "\x1b[0m\nplain" }

func TestHarnessGrid(t *testing.T) {
	h := New(&echo{}, 10, 3)
	h.Send("a", "b")
	g := h.Grid()
	if g.Cells[0][1] != (Cell{"b", "1;31"}) || g.Cells[0][2].Style != "" || g.Rows()[1] != "plain" {
		t.Fatalf("grid: %#v", g.Rows())
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	g := New(&echo{s: "hi"}, 8, 2).Grid()
	d, err := DecodeGrid(g.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, bad := FirstDiff(g, d); bad {
		t.Fatalf("round trip differs:\n%s", g.Encode())
	}
}

func TestCompareReportsFirstDiff(t *testing.T) {
	want := ParseANSI("hello\nworld", 80, 24)
	got := ParseANSI("hello\nworld", 80, 24)
	if err := Compare("T", want, got); err != nil {
		t.Fatal(err)
	}
	got.Cells[1][3].Text = "X"
	got.Cells[5][0].Text = "Y"
	err := Compare("TestSeed", want, got)
	if err == nil {
		t.Fatal("expected difference")
	}
	for _, s := range []string{"TestSeed", "80x24", "row 2", "column 4"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q lacks %q", err, s)
		}
	}
	// A style-only difference is also caught.
	got = ParseANSI("hello\nworld", 80, 24)
	got.Cells[0][0].Style = "1"
	if r, c, ok := FirstDiff(want, got); !ok || r != 0 || c != 0 {
		t.Fatal("style difference missed")
	}
}

func TestGoldenFile(t *testing.T) {
	dir := t.TempDir()
	g := New(&echo{s: "ok"}, 10, 2).Grid()
	*update = true
	Golden(t, dir, "x", g)
	*update = false
	Golden(t, dir, "x", g)
}
