//go:build windows

// Command winconsole runs a program in a new Windows console (conhost, the
// console of cmd.exe), types keys into it and prints what the console shows,
// cell by cell. It is a test tool for the terminal UI on Windows.
//
//	winconsole -cols 130 -rows 34 -wait 15s -steps "ctrl+s,wait:2s,text:hello,wait:2s" -- bellu.exe
//
// The step "ifnot:<text>:<step>" runs <step> only when <text> is not on the
// screen, for example "ifnot:┃:ctrl+s" opens the sidebar only when it is closed.
//
// Each screen is printed between "=== screen <name>" and "=== end" lines. A
// second block lists the cells whose character is not plain ASCII, with the
// console attribute, so wide or missing glyphs can be spotted.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	k32                  = windows.NewLazySystemDLL("kernel32.dll")
	pAttachConsole       = k32.NewProc("AttachConsole")
	pFreeConsole         = k32.NewProc("FreeConsole")
	pReadConsoleOutputW  = k32.NewProc("ReadConsoleOutputW")
	pWriteConsoleInputW  = k32.NewProc("WriteConsoleInputW")
	pSetBufferSize       = k32.NewProc("SetConsoleScreenBufferSize")
	pSetConsoleWindowInf = k32.NewProc("SetConsoleWindowInfo")
)

type charInfo struct {
	Char uint16
	Attr uint16
}

type keyEventRecord struct {
	EventType       uint16
	_               uint16
	KeyDown         int32
	RepeatCount     uint16
	VirtualKeyCode  uint16
	VirtualScanCode uint16
	UnicodeChar     uint16
	ControlKeyState uint32
}

const (
	startfUseCountChars = 0x00000008
	keyEvent            = 0x0001
	leftCtrlPressed     = 0x0008
	shiftPressed        = 0x0010
)

func call(p *windows.LazyProc, args ...uintptr) error {
	r, _, err := p.Call(args...)
	if r == 0 {
		return fmt.Errorf("%s: %w", p.Name, err)
	}
	return nil
}

func main() {
	cols := flag.Int("cols", 130, "console columns")
	rows := flag.Int("rows", 34, "console rows")
	wait := flag.Duration("wait", 15*time.Second, "time to wait before the first screen")
	steps := flag.String("steps", "", "comma separated steps: wait:<dur>, text:<text>, key:<name>, ctrl+<letter>, resize:<cols>x<rows>, screen:<name>, ifnot:<text>:<step>")
	dir := flag.String("dir", "", "working directory of the program")
	flag.StringVar(&shotDir, "shots", "", "folder for the PNG screenshots of the step shot:<name>; the console window is shown when set")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: winconsole [flags] -- program [args]")
		os.Exit(2)
	}
	cmdline := syscall.EscapeArg(flag.Arg(0))
	for _, a := range flag.Args()[1:] {
		cmdline += " " + syscall.EscapeArg(a)
	}

	si := &windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	si.Flags = startfUseCountChars | windows.STARTF_USESHOWWINDOW
	si.XCountChars, si.YCountChars = uint32(*cols), uint32(*rows)
	si.ShowWindow = windows.SW_SHOWMINNOACTIVE
	if shotDir != "" {
		si.ShowWindow = windows.SW_SHOWNORMAL
	}
	pi := &windows.ProcessInformation{}
	cl, _ := windows.UTF16PtrFromString(cmdline)
	var wd *uint16
	if *dir != "" {
		wd, _ = windows.UTF16PtrFromString(*dir)
	}
	if err := windows.CreateProcess(nil, cl, nil, nil, false, windows.CREATE_NEW_CONSOLE|windows.CREATE_UNICODE_ENVIRONMENT, nil, wd, si, pi); err != nil {
		fail("CreateProcess: %v", err)
	}
	defer windows.TerminateProcess(pi.Process, 0)

	// Attach to the new console. This process keeps its stdout pipe.
	_ = call(pFreeConsole)
	var attached bool
	for i := 0; i < 100; i++ {
		if call(pAttachConsole, uintptr(pi.ProcessId)) == nil {
			attached = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !attached {
		fail("could not attach to the console of pid %d", pi.ProcessId)
	}
	out := openCon("CONOUT$")
	in := openCon("CONIN$")
	resize(out, *cols, *rows)

	time.Sleep(*wait)
	screen(out, "start")
	for _, s := range strings.Split(*steps, ",") {
		step(in, out, strings.TrimSpace(s))
	}
}

func step(in, out windows.Handle, s string) {
	switch {
	case s == "":
	case strings.HasPrefix(s, "wait:"):
		d, err := time.ParseDuration(strings.TrimPrefix(s, "wait:"))
		if err != nil {
			fail("bad step %q", s)
		}
		time.Sleep(d)
	case strings.HasPrefix(s, "text:"):
		for _, r := range strings.TrimPrefix(s, "text:") {
			sendKey(in, uint16(r), vkFor(r), 0)
		}
	case strings.HasPrefix(s, "ctrl+"):
		c := strings.ToUpper(strings.TrimPrefix(s, "ctrl+"))
		if len(c) != 1 {
			fail("bad step %q", s)
		}
		sendKey(in, uint16(c[0]-'A'+1), uint16(c[0]), leftCtrlPressed)
	case s == "key:enter":
		sendKey(in, '\r', 0x0D, 0)
	case s == "key:esc":
		sendKey(in, 0x1B, 0x1B, 0)
	case s == "key:tab":
		sendKey(in, '\t', 0x09, 0)
	case s == "key:down":
		sendKey(in, 0, 0x28, 0)
	case s == "key:up":
		sendKey(in, 0, 0x26, 0)
	case strings.HasPrefix(s, "resize:"):
		var c, r int
		if _, err := fmt.Sscanf(strings.TrimPrefix(s, "resize:"), "%dx%d", &c, &r); err != nil {
			fail("bad step %q", s)
		}
		resize(out, c, r)
	case strings.HasPrefix(s, "screen:"):
		screen(out, strings.TrimPrefix(s, "screen:"))
	case strings.HasPrefix(s, "shot:"):
		shot(strings.TrimPrefix(s, "shot:"))
	case strings.HasPrefix(s, "ifnot:"):
		text, next, ok := strings.Cut(strings.TrimPrefix(s, "ifnot:"), ":")
		if !ok || text == "" {
			fail("bad step %q", s)
		}
		if !strings.Contains(strings.Join(readScreen(out), "\n"), text) {
			step(in, out, next)
		}
	default:
		fail("unknown step %q", s)
	}
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "winconsole: "+f+"\n", a...)
	os.Exit(1)
}

func openCon(name string) windows.Handle {
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		fail("open %s: %v", name, err)
	}
	return h
}

func resize(h windows.Handle, cols, rows int) {
	size := uintptr(uint32(uint16(rows))<<16 | uint32(uint16(cols)))
	_ = call(pSetBufferSize, uintptr(h), size)
	rect := windows.SmallRect{Left: 0, Top: 0, Right: int16(cols - 1), Bottom: int16(rows - 1)}
	_ = call(pSetConsoleWindowInf, uintptr(h), 1, uintptr(unsafe.Pointer(&rect)))
	_ = call(pSetBufferSize, uintptr(h), size)
}

func vkFor(r rune) uint16 {
	switch {
	case r >= 'a' && r <= 'z':
		return uint16(r - 'a' + 'A')
	case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return uint16(r)
	case r == ' ':
		return 0x20
	}
	return 0
}

func sendKey(h windows.Handle, ch, vk uint16, mods uint32) {
	recs := []keyEventRecord{
		{EventType: keyEvent, KeyDown: 1, RepeatCount: 1, VirtualKeyCode: vk, UnicodeChar: ch, ControlKeyState: mods},
		{EventType: keyEvent, KeyDown: 0, RepeatCount: 1, VirtualKeyCode: vk, UnicodeChar: ch, ControlKeyState: mods},
	}
	var n uint32
	// INPUT_RECORD is 20 bytes: EventType (2), padding (2), then the 16-byte event.
	if err := call(pWriteConsoleInputW, uintptr(h), uintptr(unsafe.Pointer(&recs[0])), uintptr(len(recs)), uintptr(unsafe.Pointer(&n))); err != nil {
		fail("%v", err)
	}
	time.Sleep(60 * time.Millisecond)
}

// readScreen returns the visible rows of the console, trailing spaces trimmed.
func readScreen(h windows.Handle) []string {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(h, &info); err != nil {
		fail("GetConsoleScreenBufferInfo: %v", err)
	}
	w := int(info.Window.Right-info.Window.Left) + 1
	ht := int(info.Window.Bottom-info.Window.Top) + 1
	buf := make([]charInfo, w*ht)
	region := info.Window
	size := uintptr(uint32(uint16(ht))<<16 | uint32(uint16(w)))
	if err := call(pReadConsoleOutputW, uintptr(h), uintptr(unsafe.Pointer(&buf[0])), size, 0, uintptr(unsafe.Pointer(&region))); err != nil {
		fail("%v", err)
	}
	rows := make([]string, ht)
	for y := 0; y < ht; y++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			r := rune(buf[y*w+x].Char)
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		rows[y] = strings.TrimRight(b.String(), " ")
	}
	return rows
}

func screen(h windows.Handle, name string) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(h, &info); err != nil {
		fail("GetConsoleScreenBufferInfo: %v", err)
	}
	w := int(info.Window.Right-info.Window.Left) + 1
	rows := readScreen(h)
	fmt.Printf("=== screen %s (%dx%d)\n", name, w, len(rows))
	for y, r := range rows {
		fmt.Printf("%02d|%s|\n", y, r)
	}
	fmt.Println("=== end")
}
