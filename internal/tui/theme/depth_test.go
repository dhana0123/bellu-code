package theme

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestQuantizeKnownValues(t *testing.T) {
	if c, i := Quantize(RGB{0xff, 0x4a, 0x23}, Color256); i != 202 || c != (RGB{255, 95, 0}) {
		t.Errorf("256: got %v %d", c, i)
	}
	// exact palette hits keep the lower index when duplicates exist (16 == 0..15 only once)
	if _, i := Quantize(RGB{0, 0, 0}, Color256); i != 0 {
		t.Errorf("black index %d", i)
	}
	if _, i := Quantize(RGB{255, 255, 255}, Color16); i != 15 {
		t.Errorf("white index %d", i)
	}
	if c, i := Quantize(RGB{1, 2, 3}, Truecolor); c != (RGB{1, 2, 3}) || i != -1 {
		t.Errorf("truecolor changed")
	}
}

func TestQuantizeMinimalAndTiesLow(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 2000; n++ {
		c := RGB{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))}
		for _, d := range []Depth{Color256, Color16} {
			size := 256
			if d == Color16 {
				size = 16
			}
			_, got := Quantize(c, d)
			want, wd := 0, -1
			for i := 0; i < size; i++ {
				if dd := dist2(c, PaletteColor(i)); wd < 0 || dd < wd {
					want, wd = i, dd
				}
			}
			if got != want {
				t.Fatalf("%v depth %d: got %d want %d", c, d, got, want)
			}
		}
	}
}

func TestBelluTotalAtAllDepths(t *testing.T) {
	th, _ := Bellu()
	for _, d := range []Depth{Truecolor, Color256, Color16} {
		for m, toks := range th.Tokens {
			for tok := range toks {
				if _, err := th.ColorAt(m, tok, d); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

type fakePatcher struct {
	err  error
	key  string
	val  any
	call int
}

func (f *fakePatcher) PatchConfig(_ context.Context, k string, v any) error {
	f.call++
	f.key, f.val = k, v
	return f.err
}

func TestModeSelection(t *testing.T) {
	s := NewModeState(SettingSystem)
	if !s.Waiting() || s.Effective() != Dark {
		t.Fatal("system without report should be dark and waiting")
	}
	s.Expire()
	if s.Waiting() || s.Effective() != Dark {
		t.Fatal("after timeout dark")
	}
	s.ReportBackground(RGB{250, 250, 250})
	if s.Effective() != Light {
		t.Fatal("system should follow light report")
	}
	s.ReportBackground(RGB{10, 10, 10})
	if s.Effective() != Dark {
		t.Fatal("system should follow dark report")
	}

	p := &fakePatcher{}
	if err := s.Select(context.Background(), SettingLight, p); err != nil || p.key != "theme.mode" || p.val != "light" || s.Effective() != Light {
		t.Fatalf("select: %v %v %v", err, p.key, p.val)
	}
}

func TestModeNotSavedKeepsMode(t *testing.T) {
	s := NewModeState(SettingDark)
	p := &fakePatcher{err: errors.New("boom")}
	err := s.Select(context.Background(), SettingLight, p)
	var ns *NotSavedError
	if !errors.As(err, &ns) || !strings.Contains(err.Error(), "mode was not saved") {
		t.Fatalf("err = %v", err)
	}
	if s.Effective() != Light {
		t.Fatal("mode must stay applied")
	}
}

func TestApplyConfigChange(t *testing.T) {
	s := NewModeState(SettingDark)
	if err := s.Apply("light"); err != nil || s.Effective() != Light {
		t.Fatal("apply light")
	}
	if err := s.Apply("sepia"); err == nil || s.Setting() != SettingLight {
		t.Fatal("invalid value must be rejected and keep setting")
	}
}

func writeTheme(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCustomThemeFallbackAndErrors(t *testing.T) {
	dir := t.TempDir()
	good := writeTheme(t, dir, "mine.json", `{"name":"Mine","dark":{"palette":{"primary":"#112233"}}}`)
	a, err := NewActive()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Use(good); err != nil {
		t.Fatal(err)
	}
	th := a.Theme()
	if c, _ := th.Color(Dark, "primary"); c.Hex() != "#112233" {
		t.Errorf("primary = %s", c.Hex())
	}
	bellu, _ := Bellu()
	want, _ := bellu.Color(Dark, "diffAdd")
	if c, _ := th.Color(Dark, "diffAdd"); c != want {
		t.Error("missing token must use Bellu value")
	}
	wl, _ := bellu.Color(Light, "primary")
	if c, _ := th.Color(Light, "primary"); c != wl {
		t.Error("missing light mode must use Bellu values")
	}

	bad := map[string]string{
		"badjson.json": `{nope`,
		"badhex.json":  `{"dark":{"palette":{"primary":"#12"}}}`,
		"badname.json": `{"dark":{"palette":{"primary":"red"}}}`,
		"missing.json": ``,
	}
	for name, body := range bad {
		p := filepath.Join(dir, name)
		if name != "missing.json" {
			writeTheme(t, dir, name, body)
		}
		err := a.Use(p)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v", name, err)
		}
		if a.Theme() != th {
			t.Errorf("%s: previous theme not kept", name)
		}
	}

	themes, _, errs := LoadDir(dir)
	if len(themes) != 1 || themes[0].Name != "Mine" || len(errs) != 3 {
		t.Errorf("LoadDir: %d themes, %d errs", len(themes), len(errs))
	}
}

var colorSGR = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func TestNoColorEmitsOnlyAttributes(t *testing.T) {
	th, _ := Bellu()
	p := Profile{Theme: th, Mode: Dark, Depth: Truecolor, NoColor: true}
	for _, r := range []Role{RoleFocus, RoleSelection, RoleDiffAdd, RoleDiffDelete, RoleError} {
		out := p.Paint(r, "x")
		attrs, sym := Attrs(r)
		if sym == "" || len(attrs) == 0 || !strings.Contains(out, sym+"x") {
			t.Errorf("role %d: %q", r, out)
		}
		for _, m := range colorSGR.FindAllStringSubmatch(out, -1) {
			for _, part := range strings.Split(m[1], ";") {
				if part != "0" && part != "1" && part != "4" && part != "7" {
					t.Errorf("role %d: color/other SGR %q in %q", r, part, out)
				}
			}
		}
	}
	if !NoColor(func(string) string { return "1" }) || NoColor(func(string) string { return "" }) {
		t.Error("NO_COLOR detection")
	}
}

func TestPaintWithColorDepths(t *testing.T) {
	th, _ := Bellu()
	if out := (Profile{th, Dark, Truecolor, false}).Paint(RoleFocus, "x"); !strings.HasPrefix(out, "\x1b[38;2;255;127;94m") {
		t.Errorf("truecolor %q", out)
	}
	if out := (Profile{th, Dark, Color256, false}).Paint(RoleFocus, "x"); !strings.HasPrefix(out, "\x1b[38;5;209m") {
		t.Errorf("256 %q", out)
	}
	if out := (Profile{th, Dark, Color16, false}).Paint(RoleFocus, "x"); !regexp.MustCompile(`^\x1b\[(3\d|9\d)m`).MatchString(out) {
		t.Errorf("16 %q", out)
	}
}
