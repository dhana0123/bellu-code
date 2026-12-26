package term

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func TestPaletteQuerySeq(t *testing.T) {
	s := PaletteQuerySeq()
	for i := 0; i < 16; i++ {
		if !strings.Contains(s, fmt.Sprintf("\x1b]4;%d;?", i)) {
			t.Fatalf("missing OSC 4 query %d", i)
		}
	}
	if !strings.Contains(s, "\x1b]10;?") || !strings.Contains(s, "\x1b]11;?") {
		t.Fatal("missing OSC 10 or 11 query")
	}
}

func TestParseXColor(t *testing.T) {
	cases := map[string]theme.RGB{
		"rgb:ffff/0000/8080": {R: 255, G: 0, B: 128},
		"rgb:ff/00/80":       {R: 255, G: 0, B: 128},
		"rgb:f/0/8":          {R: 255, G: 0, B: 136},
		"#102030":            {R: 16, G: 32, B: 48},
	}
	for in, want := range cases {
		if got, ok := ParseXColor(in); !ok || got != want {
			t.Errorf("%q = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "rgb:", "rgb:1/2", "rgb:zz/00/00", "red", "rgb:12345/0/0"} {
		if _, ok := ParseXColor(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func reply(i int) string { return fmt.Sprintf("\x1b]4;%d;rgb:%04x/0000/0000\x1b\\", i, i*0x1000) }

func TestPaletteRepliesComplete(t *testing.T) {
	var r PaletteReplies
	for i := 0; i < 16; i++ {
		if !r.Add(reply(i)) {
			t.Fatalf("reply %d refused", i)
		}
	}
	if r.Complete() || r.Missing() != 2 {
		t.Fatalf("missing %d", r.Missing())
	}
	if !r.Add("\x1b]10;rgb:ffff/ffff/ffff\a") || !r.Add("11;rgb:0000/0000/0000") {
		t.Fatal("fg or bg refused")
	}
	pal, fg, bg, ok := r.Result()
	if !ok || fg != (theme.RGB{R: 255, G: 255, B: 255}) || bg != (theme.RGB{}) || pal[15].R != 239 {
		t.Fatalf("result %v %v %v %v", pal[15], fg, bg, ok)
	}
	if r.Add("garbage") || r.Add("4;99;rgb:0/0/0") {
		t.Fatal("bad reply accepted")
	}
}

func TestQueryPaletteStopsWhenComplete(t *testing.T) {
	ch := make(chan string, 20)
	for i := 0; i < 16; i++ {
		ch <- reply(i)
	}
	ch <- "\x1b]10;rgb:ff/ff/ff\x1b\\"
	ch <- "\x1b]11;rgb:00/00/00\x1b\\"
	var out bytes.Buffer
	r, err := QueryPalette(&out, ch, time.Second)
	if err != nil || !r.Complete() {
		t.Fatalf("err %v complete %v", err, r.Complete())
	}
	if out.String() != PaletteQuerySeq() {
		t.Fatal("queries not written")
	}
}

func TestQueryPaletteTimesOutAfterTwoHundredMillis(t *testing.T) {
	ch := make(chan string)
	start := time.Now()
	r, _ := QueryPalette(&bytes.Buffer{}, ch, 0)
	el := time.Since(start)
	if r.Complete() {
		t.Fatal("complete without answers")
	}
	if el < PaletteTimeout || el > PaletteTimeout+300*time.Millisecond {
		t.Fatalf("waited %v", el)
	}
	if PaletteTimeout != 200*time.Millisecond {
		t.Fatalf("PaletteTimeout = %v", PaletteTimeout)
	}
}
