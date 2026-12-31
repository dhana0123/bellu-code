//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procReadConsoleOutputCharacterW = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleOutputCharacterW")

// startScreenDump writes the visible console text to path once a second
// whenever it changed, with the console modes and sizes first.
func startScreenDump(path string) (stop func()) {
	f, err := os.Create(path)
	if err != nil {
		return func() {}
	}
	out := windows.Handle(os.Stdout.Fd())
	in := windows.Handle(os.Stdin.Fd())
	var om, im uint32
	_ = windows.GetConsoleMode(out, &om)
	_ = windows.GetConsoleMode(in, &im)
	maj, min, build := windows.RtlGetNtVersionNumbers()
	fmt.Fprintf(f, "windows %d.%d.%d outMode=%#x inMode=%#x TERM=%q WT_SESSION=%q ConEmu=%q\n",
		maj, min, build, om, im, os.Getenv("TERM"), os.Getenv("WT_SESSION"), os.Getenv("ConEmuANSI"))
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		last := ""
		snap := func() {
			s := readScreen(out)
			if s != last {
				last = s
				fmt.Fprintf(f, "===== %s\n%s\n", time.Now().Format("15:04:05.000"), s)
			}
		}
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for n := 0; n < 600; n++ {
			select {
			case <-done:
				snap()
				return
			case <-t.C:
				snap()
			}
		}
	}()
	return func() {
		close(done)
		<-finished
		_ = f.Close()
	}
}

func readScreen(h windows.Handle) string {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(h, &info); err != nil {
		return "screen info: " + err.Error()
	}
	win := info.Window
	width := int(win.Right-win.Left) + 1
	var b strings.Builder
	fmt.Fprintf(&b, "buffer=%dx%d window=(%d,%d)-(%d,%d) cursor=(%d,%d)\n",
		info.Size.X, info.Size.Y, win.Left, win.Top, win.Right, win.Bottom, info.CursorPosition.X, info.CursorPosition.Y)
	buf := make([]uint16, width)
	for y := win.Top; y <= win.Bottom; y++ {
		var n uint32
		coord := uint32(uint16(win.Left)) | uint32(uint16(y))<<16
		r, _, _ := procReadConsoleOutputCharacterW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(width), uintptr(coord), uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			b.WriteString("?\n")
			continue
		}
		b.WriteString(strings.TrimRight(windows.UTF16ToString(buf[:n]), " "))
		b.WriteByte('|')
		b.WriteByte('\n')
	}
	return b.String()
}
