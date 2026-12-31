//go:build windows

package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shotDir string

	u32                     = windows.NewLazySystemDLL("user32.dll")
	g32                     = windows.NewLazySystemDLL("gdi32.dll")
	pGetConsoleWindow       = k32.NewProc("GetConsoleWindow")
	pGetClientRect          = u32.NewProc("GetClientRect")
	pGetDC                  = u32.NewProc("GetDC")
	pReleaseDC              = u32.NewProc("ReleaseDC")
	pPrintWindow            = u32.NewProc("PrintWindow")
	pCreateCompatibleDC     = g32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = g32.NewProc("CreateCompatibleBitmap")
	pSelectObject           = g32.NewProc("SelectObject")
	pGetDIBits              = g32.NewProc("GetDIBits")
	pDeleteObject           = g32.NewProc("DeleteObject")
	pDeleteDC               = g32.NewProc("DeleteDC")
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// shot saves the client area of the console window as <shots>/<name>.png,
// drawn by the console itself (PrintWindow), so it shows the real pixels.
func shot(name string) {
	if shotDir == "" {
		fail("shot:%s needs -shots", name)
	}
	// The GDI calls fail now and then on the CI desktop; a retry succeeds.
	for try := 1; ; try++ {
		if tryShot(name) || try == 8 {
			return
		}
		time.Sleep(700 * time.Millisecond)
	}
}

func tryShot(name string) bool {
	hwnd, _, _ := pGetConsoleWindow.Call()
	if hwnd == 0 {
		fail("no console window")
	}
	var rc struct{ L, T, R, B int32 }
	_ = call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.R-rc.L), int(rc.B-rc.T)
	if w <= 0 || h <= 0 {
		fail("console window has no area")
	}
	screenDC, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screenDC)
	memDC, _, _ := pCreateCompatibleDC.Call(screenDC)
	defer pDeleteDC.Call(memDC)
	bmp, _, _ := pCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(memDC, bmp)
	// PW_CLIENTONLY | PW_RENDERFULLCONTENT
	if r, _, _ := pPrintWindow.Call(hwnd, memDC, 1|2); r == 0 {
		pSelectObject.Call(memDC, old)
		fmt.Fprintf(os.Stderr, "winconsole: shot %s: PrintWindow failed\n", name)
		return false
	}
	pSelectObject.Call(memDC, old)

	hdr := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	hdr.Size = uint32(unsafe.Sizeof(hdr))
	pix := make([]byte, w*h*4)
	if r, _, _ := pGetDIBits.Call(memDC, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&hdr)), 0); r == 0 {
		fmt.Fprintf(os.Stderr, "winconsole: shot %s: GetDIBits failed\n", name)
		return false
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Pix[i*4+0] = pix[i*4+2]
		img.Pix[i*4+1] = pix[i*4+1]
		img.Pix[i*4+2] = pix[i*4+0]
		img.Pix[i*4+3] = 255
	}
	_ = os.MkdirAll(shotDir, 0o755)
	f, err := os.Create(filepath.Join(shotDir, name+".png"))
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fail("%v", err)
	}
	return true
}
