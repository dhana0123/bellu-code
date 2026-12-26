//go:build linux

package term

// PTY tests of Requirement 21: the OSC palette answers (21.102), the bell
// fallback of the attention sound (21.157) and the alternate screen with raw
// mode on a real terminal (Requirement 1).

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// ptyPair is a pseudo terminal. The program side is tty, the terminal side is
// master; output is everything the program wrote.
type ptyPair struct {
	master, tty *os.File
	mu          sync.Mutex
	out         bytes.Buffer
}

func openPair(t *testing.T) *ptyPair {
	t.Helper()
	m, s, err := pty.Open()
	if err != nil {
		t.Skipf("no pseudo terminal: %v", err)
	}
	p := &ptyPair{master: m, tty: s}
	t.Cleanup(func() { _ = s.Close(); _ = m.Close() })
	return p
}

// collect copies what the program wrote into out until the master closes.
func (p *ptyPair) collect() {
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.master.Read(buf)
			if n > 0 {
				p.mu.Lock()
				p.out.Write(buf[:n])
				p.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
}

func (p *ptyPair) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *ptyPair) waitOutput(t *testing.T, what string, cond func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if o := p.output(); cond(o) {
			return o
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; output=%q", what, p.output())
	return ""
}

// makeRaw puts the tty in raw mode and returns the restore function.
func (p *ptyPair) makeRaw() (func() error, error) {
	fd := int(p.tty.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() error { return unix.IoctlSetTermios(fd, unix.TCSETS, old) }, nil
}

func (p *ptyPair) lflag(t *testing.T) uint32 {
	t.Helper()
	tio, err := unix.IoctlGetTermios(int(p.tty.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	return tio.Lflag
}

// splitOSC returns the complete OSC answers (ended by ST or BEL) in buf and
// the rest.
func splitOSC(buf string) (answers []string, rest string) {
	for {
		i := strings.Index(buf, "\x1b]")
		if i < 0 {
			return answers, ""
		}
		end, n := -1, 0
		if j := strings.Index(buf[i:], "\x1b\\"); j >= 0 {
			end, n = i+j, 2
		}
		if j := strings.Index(buf[i:], "\a"); j >= 0 && (end < 0 || i+j < end) {
			end, n = i+j, 1
		}
		if end < 0 {
			return answers, buf[i:]
		}
		answers = append(answers, buf[i:end+n])
		buf = buf[end+n:]
	}
}

// answerQueries is a terminal emulator: when the queries of PaletteQuerySeq
// arrive on the master, it answers with the 16 palette entries, the default
// foreground and the default background, in 16-bit X colors.
func (p *ptyPair) answerQueries(fg, bg [3]uint8, skip map[int]bool) {
	go func() {
		var seen string
		buf := make([]byte, 4096)
		for {
			n, err := p.master.Read(buf)
			if n > 0 {
				p.mu.Lock()
				p.out.Write(buf[:n])
				p.mu.Unlock()
				seen += string(buf[:n])
			}
			if err != nil {
				return
			}
			if strings.Contains(seen, PaletteQuerySeq()) {
				var b strings.Builder
				for i := 0; i < 16; i++ {
					if skip[i] {
						continue
					}
					fmt.Fprintf(&b, "\x1b]4;%d;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", i, i*16, i*16, 0, 0, 0xff-i, 0xff-i)
				}
				fmt.Fprintf(&b, "\x1b]10;rgb:%02x%02x/%02x%02x/%02x%02x\a", fg[0], fg[0], fg[1], fg[1], fg[2], fg[2])
				fmt.Fprintf(&b, "\x1b]11;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", bg[0], bg[0], bg[1], bg[1], bg[2], bg[2])
				_, _ = p.master.WriteString(b.String())
				return
			}
		}
	}()
}

// readAnswers reads the OSC answers from the tty the way the TUI input reader
// does and sends each to replies.
func (p *ptyPair) readAnswers(replies chan<- string) {
	go func() {
		defer close(replies)
		var pending string
		buf := make([]byte, 4096)
		for {
			n, err := p.tty.Read(buf)
			if n > 0 {
				var got []string
				got, pending = splitOSC(pending + string(buf[:n]))
				for _, a := range got {
					replies <- a
				}
			}
			if err != nil {
				return
			}
		}
	}()
}

func TestPTYPaletteAnswersGiveTheTerminalTheme(t *testing.T) {
	p := openPair(t)
	restore, err := p.makeRaw()
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	p.answerQueries([3]uint8{0xee, 0xee, 0xee}, [3]uint8{0x10, 0x12, 0x14}, nil)
	replies := make(chan string, 32)
	p.readAnswers(replies)

	start := time.Now()
	r, err := QueryPalette(p.tty, replies, 0)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) >= PaletteTimeout {
		t.Fatalf("a complete answer waited for the timeout (%v)", time.Since(start))
	}
	pal, fg, bg, ok := r.Result()
	if !ok {
		t.Fatalf("incomplete: missing %d", r.Missing())
	}
	if fg != (theme.RGB{R: 0xee, G: 0xee, B: 0xee}) || bg != (theme.RGB{R: 0x10, G: 0x12, B: 0x14}) {
		t.Fatalf("fg %v bg %v", fg, bg)
	}
	if pal[3] != (theme.RGB{R: 0x30, G: 0, B: 0xff - 3}) {
		t.Fatalf("palette 3 = %v", pal[3])
	}
	if _, err := theme.DeriveTerminal(pal, fg, bg); err != nil {
		t.Fatalf("Terminal theme from the answers: %v", err)
	}
	if theme.BackgroundMode(bg) != theme.Dark {
		t.Fatalf("mode %v", theme.BackgroundMode(bg))
	}
	if !strings.Contains(p.output(), "\x1b]11;?") {
		t.Fatalf("the background query was not written: %q", p.output())
	}
}

func TestPTYPaletteWithMissingAnswersEndsAtTwoHundredMillis(t *testing.T) {
	p := openPair(t)
	restore, err := p.makeRaw()
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	p.answerQueries([3]uint8{1, 2, 3}, [3]uint8{4, 5, 6}, map[int]bool{7: true})
	replies := make(chan string, 32)
	p.readAnswers(replies)

	start := time.Now()
	r, err := QueryPalette(p.tty, replies, 0)
	el := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if r.Complete() || r.Missing() != 1 {
		t.Fatalf("complete %v missing %d", r.Complete(), r.Missing())
	}
	if el < PaletteTimeout || el > PaletteTimeout+400*time.Millisecond {
		t.Fatalf("waited %v", el)
	}
}

func TestPTYSplitOSCHandlesBothTerminators(t *testing.T) {
	got, rest := splitOSC("junk\x1b]10;rgb:ff/ff/ff\a\x1b]11;rgb:00/00/00\x1b\\\x1b]4;1;rgb:0")
	if len(got) != 2 || !strings.HasSuffix(got[0], "\a") || !strings.HasSuffix(got[1], "\x1b\\") || !strings.HasPrefix(rest, "\x1b]4;1") {
		t.Fatalf("answers %q rest %q", got, rest)
	}
}

func TestPTYSoundFallsBackToTheBellWithoutAnError(t *testing.T) {
	p := openPair(t)
	p.collect()
	failing := &fakeExec{have: map[string]bool{"paplay": true}, fail: map[string]bool{"paplay": true}}
	for name, sp := range map[string]SoundPlayer{
		"no player":    {GOOS: "linux", LookPath: (&fakeExec{have: map[string]bool{}}).look, Run: (&fakeExec{}).run, TempDir: t.TempDir(), Bell: p.tty},
		"player fails": {GOOS: "linux", LookPath: failing.look, Run: failing.run, TempDir: t.TempDir(), Bell: p.tty},
	} {
		before := strings.Count(p.output(), "\a")
		if sp.Play(SoundDone, 0.5) {
			t.Fatalf("%s: reported played", name)
		}
		p.waitOutput(t, name+" bell", func(o string) bool { return strings.Count(o, "\a") == before+1 })
	}
}

func TestPTYAlternateScreenIsLeftLastAndRawModeIsRestored(t *testing.T) {
	p := openPair(t)
	p.collect()
	before := p.lflag(t)
	if before&unix.ECHO == 0 || before&unix.ICANON == 0 {
		t.Skip("the pseudo terminal does not start in cooked mode")
	}
	g := NewGuard(Config{Out: p.tty, Stderr: io.Discard, EnterRaw: p.makeRaw, Mouse: true, Paste: true})
	if err := g.Enter(); err != nil {
		t.Fatal(err)
	}
	o := p.waitOutput(t, "the alternate screen", func(o string) bool { return strings.Contains(o, SeqAltScreenOn) })
	if !strings.Contains(o, SeqMouseOn) || !strings.Contains(o, SeqPasteOn) {
		t.Fatalf("input modes missing: %q", o)
	}
	if l := p.lflag(t); l&unix.ECHO != 0 || l&unix.ICANON != 0 {
		t.Fatalf("not in raw mode while the program runs: %#x", l)
	}
	if err := g.Restore(); err != nil {
		t.Fatal(err)
	}
	o = p.waitOutput(t, "the alternate screen exit", func(o string) bool { return strings.Contains(o, SeqAltScreenOff) })
	if !strings.HasSuffix(o, SeqAltScreenOff) {
		t.Fatalf("the alternate screen is not left last: %q", o)
	}
	if l := p.lflag(t); l != before {
		t.Fatalf("terminal mode not restored: %#x, want %#x", l, before)
	}
}
