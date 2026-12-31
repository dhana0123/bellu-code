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
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	g32               = windows.NewLazySystemDLL("gdi32.dll")
	pCreateFontW      = g32.NewProc("CreateFontW")
	pCreateCompatDC   = g32.NewProc("CreateCompatibleDC")
	pSelectObject     = g32.NewProc("SelectObject")
	pGetGlyphIndicesW = g32.NewProc("GetGlyphIndicesW")
)

func main() {
	font := flag.String("font", "Consolas", "font face name")
	flag.Parse()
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
