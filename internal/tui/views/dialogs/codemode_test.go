package dialogs

// Tests of the code-mode Dialog (Requirements 22.39 to 22.41).

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func codeArgs(over map[string]string) map[string]string {
	a := map[string]string{"code": "let a = 1;\nreturn a", "output": "1", "failed": "0", "status": "completed", "duration_ms": "1500"}
	for k, v := range over {
		a[k] = v
	}
	return a
}

func plainText(lines []string) string {
	return codeANSI.ReplaceAllString(strings.Join(lines, "\n"), "")
}

func TestCodeModeStatusLines(t *testing.T) {
	for _, c := range []struct {
		status string
		ms     int64
		want   string
	}{
		{"pending", 0, "Receiving code…"},
		{"running", 0, "Running"},
		{"completed", 1500, "Completed · 1.5s"},
		{"completed", 80, "Completed · 80ms"},
		{"error", 125000, "Failed · 2m 5s"},
		{"completed", -1, "Completed"},
	} {
		if got := CodeModeStatus(c.status, c.ms); got != c.want {
			t.Errorf("%s/%d: %q, want %q", c.status, c.ms, got, c.want)
		}
	}
}

func TestCodeModeShowsCodeOutputAndGutter(t *testing.T) {
	d := NewCodeMode(store.NewState(), codeArgs(map[string]string{"output": `{"a":[1,2]}`}))
	got := plainText(d.Render(60, 24))
	for _, want := range []string{"execute", "Completed · 1.5s", "Code", "1 │ let a = 1;", "2 │ return a", "Output", "1 │ {", `2 │   "a": [`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestCodeModeRemovesANSIFromTheOutput(t *testing.T) {
	d := NewCodeMode(store.NewState(), codeArgs(map[string]string{"output": "\x1b[31mred\x1b[0m\r\ndone"}))
	if got := d.Output(); got != "red\ndone" {
		t.Fatalf("output %q", got)
	}
}

func TestCodeModeFailedOutputUsesTheErrorToken(t *testing.T) {
	st := store.NewState()
	d := NewCodeMode(st, codeArgs(map[string]string{"output": "TypeError: x", "failed": "1", "status": "error"}))
	raw := strings.Join(d.Render(60, 24), "\n")
	if !strings.Contains(raw, "Failed · 1.5s") {
		t.Fatalf("no failed status:\n%s", raw)
	}
	errSeq := d.sty.paint(tokError, "TypeError: x")
	if errSeq == "TypeError: x" {
		t.Skip("no color in this environment")
	}
	if !strings.Contains(raw, errSeq) {
		t.Fatalf("the error text is not in the error token:\n%q", raw)
	}
}

func TestCodeModeScrollsAndStaysInRange(t *testing.T) {
	var code []string
	for i := 0; i < 40; i++ {
		code = append(code, "line")
	}
	d := NewCodeMode(store.NewState(), codeArgs(map[string]string{"code": strings.Join(code, "\n")}))
	d.Render(50, 12)
	press := func(name string) {
		c, err := keys.ParseChord(name)
		if err != nil {
			t.Fatal(err)
		}
		d.Key(Key{Chord: c})
		d.Render(50, 12)
	}
	press("down")
	if d.scroll != 1 {
		t.Fatalf("down: %d", d.scroll)
	}
	press("pgdn")
	if d.scroll != 1+8 {
		t.Fatalf("pgdn: %d", d.scroll)
	}
	press("end")
	last := d.scroll
	if last <= 0 || last > len(d.content(50)) {
		t.Fatalf("end: %d", last)
	}
	press("down")
	if d.scroll != last {
		t.Fatalf("down past the end moved to %d", d.scroll)
	}
	press("home")
	press("up")
	if d.scroll != 0 {
		t.Fatalf("home, up: %d", d.scroll)
	}
	d.Mouse(Mouse{Wheel: 1, Rows: 4})
	if d.scroll != 4 {
		t.Fatalf("wheel: %d", d.scroll)
	}
}

func TestCodeModeCopyKeysEmitTheTextAndShowCopied(t *testing.T) {
	d := NewCodeMode(store.NewState(), codeArgs(nil))
	d.Key(Key{Text: "c"})
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyText || em.Effects[0].Args["text"] != "let a = 1;\nreturn a" {
		t.Fatalf("copy code: %+v", em.Effects)
	}
	if !strings.Contains(plainText(d.Render(60, 12)), "✓ copied") {
		t.Fatal("no ✓ copied after c")
	}
	d.Key(Key{Text: "o"})
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Args["text"] != "1" {
		t.Fatalf("copy output: %+v", em.Effects)
	}
	d.Key(Key{Chord: keys.Chord{Key: "x"}, Text: "x"})
	if strings.Contains(plainText(d.Render(60, 12)), "✓ copied") {
		t.Fatal("✓ copied stays after another key")
	}
}

func TestCodeModeClosesOnEscAndQ(t *testing.T) {
	d := NewCodeMode(store.NewState(), codeArgs(nil))
	if !d.Key(Key{Text: "q"}).Done {
		t.Fatal("q does not close")
	}
	c, _ := keys.ParseChord("esc")
	if !d.Key(Key{Chord: c}).Done {
		t.Fatal("esc does not close")
	}
}

func TestCodeModeIsRegisteredAndFitsTheSize(t *testing.T) {
	f, ok := Lookup(KindCodeMode)
	if !ok {
		t.Fatal("not registered")
	}
	e := f(Env{State: store.NewState()}, store.DialogState{Kind: KindCodeMode, Args: codeArgs(nil)})
	for _, sz := range [][2]int{{20, 5}, {40, 3}, {80, 20}} {
		lines := e.Dialog.Render(sz[0], sz[1])
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
	}
}
