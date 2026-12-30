package theme

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func ansiPalette() [16]RGB {
	var p [16]RGB
	p[paletteRed] = RGB{200, 30, 30}
	p[paletteGreen] = RGB{30, 200, 30}
	p[paletteYellow] = RGB{200, 200, 30}
	p[paletteBlue] = RGB{30, 30, 200}
	return p
}

func TestFromTerminalDerivesTokens(t *testing.T) {
	bg, fg := RGB{10, 10, 10}, RGB{240, 240, 240}
	pal := ansiPalette()
	th, ok := FromTerminal(pal, fg, bg)
	if !ok || th == nil {
		t.Fatal("not ok")
	}
	if th.Name != TerminalThemeName {
		t.Fatalf("name %q", th.Name)
	}
	want := map[Token]RGB{
		"surface-base": bg, "text-base": fg, "text-strong": fg,
		"error": pal[1], "success": pal[2], "warning": pal[3], "info": pal[4],
		"diffAdd": Mix(pal[2], bg, 20), "diffDelete": Mix(pal[1], bg, 20),
	}
	for tok, w := range want {
		if got, err := th.Color(Dark, tok); err != nil || got != w {
			t.Errorf("%s = %v (%v), want %v", tok, got, err, w)
		}
	}
	if p, _ := th.Color(Dark, "primary"); p.Hex() != "#ff4a23" {
		t.Errorf("primary %s", p.Hex())
	}
}

func TestFromTerminalDiffMixIsTwentyPercent(t *testing.T) {
	got := Mix(RGB{200, 100, 0}, RGB{0, 0, 100}, 20)
	if got != (RGB{40, 20, 80}) {
		t.Fatalf("mix = %v", got)
	}
}

func TestFromTerminalLowContrast(t *testing.T) {
	_, err := DeriveTerminal(ansiPalette(), RGB{120, 120, 120}, RGB{130, 130, 130})
	if !errors.Is(err, ErrLowContrast) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := FromTerminal(ansiPalette(), RGB{120, 120, 120}, RGB{130, 130, 130}); ok {
		t.Fatal("low contrast accepted")
	}
}

func TestContrastBounds(t *testing.T) {
	if c := Contrast(RGB{0, 0, 0}, RGB{255, 255, 255}); c < 20.9 || c > 21.1 {
		t.Fatalf("black on white %v", c)
	}
	if c := Contrast(RGB{9, 9, 9}, RGB{9, 9, 9}); c != 1 {
		t.Fatalf("same color %v", c)
	}
}

// Feature: bellu-code-tui, Property 78: The terminal-palette theme keeps the brand and the contrast
// **Validates: Requirements 21.103, 21.104**
func TestPropDerivedTerminalThemeKeepsPrimaryAndContrast(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		c := func(n string) RGB {
			// Mix full-range colors with near-black, near-white and gray ones,
			// so both readable and unreadable pairs are common.
			return rapid.OneOf(
				rapid.Custom(func(t *rapid.T) RGB {
					return RGB{rapid.Uint8().Draw(t, "r"), rapid.Uint8().Draw(t, "g"), rapid.Uint8().Draw(t, "b")}
				}),
				rapid.Custom(func(t *rapid.T) RGB {
					v := rapid.SampledFrom([]uint8{0, 20, 60, 120, 128, 135, 200, 235, 255}).Draw(t, "v")
					return RGB{v, v, v}
				}),
			).Draw(t, n)
		}
		var pal [16]RGB
		for i := range pal {
			pal[i] = c("p")
		}
		fg, bg := c("fg"), c("bg")
		th, err := DeriveTerminal(pal, fg, bg)
		if err != nil {
			// Reported as unusable, so the caller falls back to the Bellu palette.
			if !errors.Is(err, ErrLowContrast) || th != nil {
				t.Fatalf("unexpected result %v, %v", th, err)
			}
			if Contrast(fg, bg) >= MinTextContrast {
				t.Fatalf("readable pair (%v) reported unusable", Contrast(fg, bg))
			}
			if _, ok := FromTerminal(pal, fg, bg); ok {
				t.Fatal("FromTerminal accepted an unusable palette")
			}
			return
		}
		mode := BackgroundMode(bg)
		if p, _ := th.Color(mode, "primary"); p.Hex() != "#ff4a23" {
			t.Fatalf("primary %s", p.Hex())
		}
		s, _ := th.Color(mode, SurfaceBase)
		// The text tokens the derivation sets are text-base and text-strong. The
		// muted Bellu tokens (text-weak, text-weaker) are below 4.5 in the
		// Bellu palette itself and are not part of the terminal derivation.
		for _, tok := range []Token{"text-base", "text-strong"} {
			col, _ := th.Color(mode, tok)
			if r := Contrast(col, s); r < MinTextContrast {
				t.Fatalf("%s has contrast %.2f against surface-base", tok, r)
			}
		}
	})
}
