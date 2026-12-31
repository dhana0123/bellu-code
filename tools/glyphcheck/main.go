//go:build windows

// Command glyphcheck prints the characters of a text file that a Windows font
// has no glyph for, as Go map entries. cmd.exe (conhost) draws such
// characters as an empty box.
//
//	glyphcheck -font Consolas runes.txt
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

var safe bool

var (
	g32               = windows.NewLazySystemDLL("gdi32.dll")
	pCreateFontW      = g32.NewProc("CreateFontW")
	pCreateCompatDC   = g32.NewProc("CreateCompatibleDC")
	pSelectObject     = g32.NewProc("SelectObject")
	pGetGlyphIndicesW = g32.NewProc("GetGlyphIndicesW")
)

func main() {
	font := flag.String("font", "Consolas", "font face name")
	page := flag.Bool("page", false, "print every character as a colored cell the way the TUI writes it, then wait")
	flag.BoolVar(&safe, "safe", false, "with -page, print each character as the TUI does in the Windows console (render.ConsoleSafe)")
	flag.Parse()
	if *page {
		printPage(flag.Arg(0))
		return
	}
	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	seen := map[rune]bool{}
	for _, r := range string(data) {
		if r > 0x7f {
			seen[r] = true
		}
	}
	runes := make([]rune, 0, len(seen))
	for r := range seen {
		runes = append(runes, r)
	}
	sort.Slice(runes, func(i, j int) bool { return runes[i] < runes[j] })

	name, _ := windows.UTF16PtrFromString(*font)
	hf, _, _ := pCreateFontW.Call(uintptr(16), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(name)))
	dc, _, _ := pCreateCompatDC.Call(0)
	pSelectObject.Call(dc, hf)
	face := make([]uint16, 64)
	g32.NewProc("GetTextFaceW").Call(dc, 64, uintptr(unsafe.Pointer(&face[0])))
	if got := windows.UTF16ToString(face); got != *font {
		fmt.Printf("font %s is not installed (got %s); skipped\n", *font, got)
		return
	}
	missing := 0
	for _, r := range runes {
		u := windows.StringToUTF16(string(r))
		u = u[:len(u)-1]
		if len(u) != 1 { // outside the BMP: conhost cannot draw it in one cell anyway
			fmt.Printf("%q: missing (non-BMP)\n", r)
			missing++
			continue
		}
		var idx uint16
		// GGI_MARK_NONEXISTING_GLYPHS = 1: a missing glyph gives 0xFFFF.
		pGetGlyphIndicesW.Call(dc, uintptr(unsafe.Pointer(&u[0])), 1, uintptr(unsafe.Pointer(&idx)), 1)
		if idx == 0xFFFF {
			fmt.Printf("%q U+%04X missing\n", r, r)
			missing++
		}
	}
	fmt.Printf("checked %d characters, %d missing in %s\n", len(runes), missing, *font)
}

// printPage writes each non-ASCII character of the file as "XXXX c" with the
// character in a 256-color foreground on a gray background, through the same
// path as the TUI (UTF-8 with VT sequences on os.Stdout), 12 cells a row.
func printPage(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	set := map[rune]bool{}
	for _, r := range string(data) {
		if r > 0x7f && r < 0x10000 && r != 0xFEFF && r != 0xFFFD {
			set[r] = true
		}
	}
	runes := make([]rune, 0, len(set))
	for r := range set {
		runes = append(runes, r)
	}
	sort.Slice(runes, func(i, j int) bool { return runes[i] < runes[j] })
	out := windows.Handle(os.Stdout.Fd())
	var mode uint32
	_ = windows.GetConsoleMode(out, &mode)
	_ = windows.SetConsoleMode(out, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	var b []byte
	for i, r := range runes {
		c := string(r)
		if safe {
			c = render.ConsoleSafe(c)
		}
		b = fmt.Appendf(b, "%04X \x1b[38;5;202;48;5;235m%s\x1b[m  ", r, c)
		if i%12 == 11 {
			b = append(b, '\n')
		}
	}
	b = append(b, '\n')
	_, _ = os.Stdout.Write(b)
	time.Sleep(time.Hour)
}
