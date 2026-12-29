package screens

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

var t0 = time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

func plain(rows []string) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(stripANSI(r) + "\n")
	}
	return b.String()
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			for i < len(s) && (s[i] < '@' || s[i] > '~' || s[i] == '[') {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func key(s string) dialogs.Key {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	k := dialogs.Key{Chord: c}
	if len([]rune(s)) == 1 {
		k.Text = s
	}
	return k
}

// ---- Startup_Splash (21.108, 21.109, 21.110) ----

func TestSplashNotDrawnWhenDataArrivesInTime(t *testing.T) {
	var s Splash
	if d := s.OnData(t0.Add(100 * time.Millisecond)); d != 0 {
		t.Fatalf("hold %v", d)
	}
	s.OnDelay(t0.Add(SplashDelay)) // the timer fires later and finds the data in
	if s.Visible() {
		t.Fatal("splash drawn although the data came within 500 ms")
	}
	if !s.Done() {
		t.Fatal("splash not done")
	}
}

func TestSplashShownAtLeastOneSecond(t *testing.T) {
	var s Splash
	s.OnDelay(t0.Add(SplashDelay))
	if !s.Visible() {
		t.Fatal("splash not drawn after 500 ms without data")
	}
	at := t0.Add(SplashDelay + 300*time.Millisecond)
	hold := s.OnData(at)
	if hold != 700*time.Millisecond {
		t.Fatalf("hold %v, want 700ms", hold)
	}
	s.Expire(at)
	if !s.Visible() {
		t.Fatal("hidden before one second")
	}
	s.Expire(t0.Add(SplashDelay + SplashMinShown))
	if s.Visible() {
		t.Fatal("still visible after one second")
	}
}

func TestSplashDataAfterHoldTimeHidesAtOnce(t *testing.T) {
	var s Splash
	s.OnDelay(t0)
	if d := s.OnData(t0.Add(3 * time.Second)); d != 0 || s.Visible() {
		t.Fatalf("hold %v visible %v", d, s.Visible())
	}
}

// Property: for any arrival time of the data, the splash is either never drawn
// (data within 500 ms) or visible for at least one second after it was drawn.
func TestPropSplashHoldTime(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		arrive := time.Duration(rapid.IntRange(0, 5000).Draw(t, "ms")) * time.Millisecond
		var s Splash
		drawn := false
		if arrive >= SplashDelay {
			s.OnDelay(t0.Add(SplashDelay))
			drawn = s.Visible()
		}
		hold := s.OnData(t0.Add(arrive))
		if arrive < SplashDelay {
			s.OnDelay(t0.Add(SplashDelay))
			if s.Visible() || drawn {
				t.Fatal("drawn for fast data")
			}
			return
		}
		if !drawn {
			t.Fatal("not drawn for slow data")
		}
		shown := arrive - SplashDelay + hold
		if shown < SplashMinShown {
			t.Fatalf("shown only %v", shown)
		}
	})
}

func TestSplashLinesFillTerminalWithBrandingAndText(t *testing.T) {
	var s Splash
	s.OnDelay(t0)
	rows := SplashLines(60, 20, PainterFor("dark"), &s, "⠋")
	if len(rows) != 20 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if render.Width(r) != 60 {
			t.Fatalf("row %d is %d wide", i, render.Width(r))
		}
	}
	text := plain(rows)
	for _, want := range []string{WordmarkRows[0], Name, "⠋ " + TextConnecting} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(strings.Join(rows, ""), "\x1b[38;2;255;127;94m") {
		t.Fatal("wordmark is not drawn in the primary color #FF4A23")
	}
	s.SetConnected()
	if !strings.Contains(plain(SplashLines(60, 20, PainterFor("dark"), &s, "⠋")), TextLoading) {
		t.Fatal("no loading text once connected")
	}
}

func TestSplashErrorShowsRetryAndQuit(t *testing.T) {
	var s Splash
	s.OnDelay(t0)
	s.SetError("The Core cannot be reached.")
	text := plain(SplashLines(60, 20, PainterFor("dark"), &s, "⠋"))
	for _, want := range []string{"The Core cannot be reached.", "r Retry", "q Quit"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, TextConnecting) {
		t.Fatal("spinner text stays with the error")
	}
}

func TestSpinnerGlyphStaticWithoutAnimation(t *testing.T) {
	if SpinnerGlyph(0, false) != SpinnerGlyph(time.Second, false) {
		t.Fatal("static glyph changes")
	}
	if SpinnerGlyph(0, true) == SpinnerGlyph(render.SpinnerInterval, true) {
		t.Fatal("animated glyph does not change")
	}
}

// ---- Error_Screen (21.111, 21.112) ----

func newCrash() *Crash {
	return &Crash{Message: "boom: index out of range", Stack: strings.Repeat("goroutine 1 [running]:\nmain.f()\n\t/x.go:1\n", 30),
		Version: "1.2.3", OS: "linux/amd64", Term: "xterm-256color", Dark: true}
}

func TestCrashRenderFixedPalette(t *testing.T) {
	c := newCrash()
	rows := c.Render(80, 24)
	if len(rows) != 24 {
		t.Fatalf("%d rows", len(rows))
	}
	text := plain(rows)
	for _, want := range []string{CrashTitle, "boom: index out of range", "c Copy report", "r Restart", "q Quit", "goroutine 1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	all := strings.Join(rows, "")
	if !strings.Contains(all, "38;2;255;74;35") { // #FF4A23
		t.Fatal("no primary color")
	}
	if !strings.Contains(all, "48;2;10;10;10") { // #0A0A0A
		t.Fatal("dark background is not #0A0A0A")
	}
	c.Dark = false
	if !strings.Contains(strings.Join(c.Render(80, 24), ""), "48;2;255;255;255") {
		t.Fatal("light background is not #FFFFFF")
	}
	for i, r := range rows {
		if render.Width(r) != 80 {
			t.Fatalf("row %d is %d wide", i, render.Width(r))
		}
	}
}

func TestCrashKeysAndScroll(t *testing.T) {
	c := newCrash()
	for k, want := range map[string]CrashAction{"c": CrashCopy, "r": CrashRestart, "q": CrashQuit, "x": CrashNone} {
		if got := c.Key(k, 10); got != want {
			t.Errorf("key %s = %v, want %v", k, got, want)
		}
	}
	c.Key("down", 10)
	c.Key("down", 10)
	if c.Offset() != 2 {
		t.Fatalf("offset %d", c.Offset())
	}
	c.Key("end", 10)
	if c.Offset() != len(c.stackLines())-10 {
		t.Fatalf("end offset %d", c.Offset())
	}
	c.Key("home", 10)
	c.Key("up", 10)
	if c.Offset() != 0 {
		t.Fatalf("offset below zero: %d", c.Offset())
	}
}

func TestCrashReportHasVersionOSTerminalMessageStack(t *testing.T) {
	r := newCrash().Report()
	for _, want := range []string{"1.2.3", "linux/amd64", "xterm-256color", "boom: index out of range", "main.f()"} {
		if !strings.Contains(r, want) {
			t.Fatalf("report lacks %q:\n%s", want, r)
		}
	}
}

func TestCrashNoticeAndNoColor(t *testing.T) {
	c := newCrash()
	c.NoColor = true
	c.Notice = "Copied"
	text := strings.Join(c.Render(80, 24), "\n")
	if strings.Contains(text, "\x1b") {
		t.Fatal("escape sequences with NoColor")
	}
	if !strings.Contains(text, "Copied") {
		t.Fatal("no notice")
	}
}

// ---- Diagnostics_Screen (21.114, 21.115) ----

func TestFailureLinesAndFromError(t *testing.T) {
	f := FailureFromError("GET", "/api/config", &api.APIError{Status: 500, Message: "db down"}, "0.9.1", t0)
	text := strings.Join(f.Lines(), "\n")
	for _, want := range []string{"GET /api/config", "500", "db down", "0.9.1", "2025-01-01 12:00:00"} {
		if !strings.Contains(text, want) {
			t.Fatalf("lacks %q:\n%s", want, text)
		}
	}
	g := FailureFromError("GET", "/x", errors.New("dial tcp: refused"), "", t0)
	if g.Status != 0 || !strings.Contains(strings.Join(g.Lines(), "\n"), "no answer") {
		t.Fatalf("transport failure: %+v", g)
	}
}

func TestDiagnosticsTextHasNoCredential(t *testing.T) {
	f := FailureFromError("POST", "/api/auth", errors.New("denied: Authorization: Bearer sk-secretvalue1234567890abcdef"), "1", t0)
	text := DiagnosticsText([]Failure{f})
	if strings.Contains(text, "sk-secretvalue1234567890abcdef") {
		t.Fatalf("credential in the diagnostics text:\n%s", text)
	}
	if !strings.Contains(text, "POST /api/auth") {
		t.Fatalf("lost the request:\n%s", text)
	}
}

func TestDiagnosticsDialogActions(t *testing.T) {
	f := FailureFromError("GET", "/api/skill", &api.APIError{Status: 404, Message: "nope"}, "1.0", t0)
	d := NewDiagnostics([]Failure{f}, PainterFor("dark"))
	text := plain(d.Render(70, 16))
	for _, want := range []string{"GET /api/skill", "404", "Retry", "Copy diagnostics"} {
		if !strings.Contains(text, want) {
			t.Fatalf("lacks %q:\n%s", want, text)
		}
	}
	if r := d.Key(key("c")); r.Done {
		t.Fatal("copy closes the dialog")
	}
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopy || em.Effects[0].Args["label"] != "Copied" ||
		!strings.Contains(em.Effects[0].Args["text"], "GET /api/skill") {
		t.Fatalf("copy effect %+v", em.Effects)
	}
	r := d.Key(key("r"))
	if _, ok := r.Value.(DiagnosticsRetry); !ok || !r.Done || !r.Accepted {
		t.Fatalf("retry result %+v", r)
	}
}

// ---- Update dialog (21.116 to 21.119) ----

func TestParseCheck(t *testing.T) {
	i, l, a, ok := ParseCheck("update available: installed 1.0.0, latest 1.1.0\n")
	if !ok || !a || i != "1.0.0" || l != "1.1.0" {
		t.Fatalf("%v %v %v %v", i, l, a, ok)
	}
	if i, _, a, ok := ParseCheck("up to date (1.0.0)"); !ok || a || i != "1.0.0" {
		t.Fatal("up to date")
	}
	if _, _, _, ok := ParseCheck("endpoints.update is not set"); ok {
		t.Fatal("unknown text parsed")
	}
}

func updateDialog(installed, latest string) *Update {
	return NewUpdate(installed, latest, PainterFor("dark"), false, func() time.Time { return t0 })
}

func TestUpdateDialogStatesFromBanner(t *testing.T) {
	if u := updateDialog("1.0.0", "1.1.0"); u.State() != UpdateAvailable {
		t.Fatalf("state %s", u.State())
	}
	u := updateDialog("1.0.0", "1.0.0")
	if u.State() != UpdateCurrent {
		t.Fatalf("state %s", u.State())
	}
	u = updateDialog("1.0.0", "")
	if u.State() != UpdateChecking {
		t.Fatalf("state %s", u.State())
	}
	if em := u.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffUpdateCheck {
		t.Fatalf("effects %+v", em.Effects)
	}
	u.Update(UpdateChecked{Installed: "1.0.0", Latest: "2.0.0", Available: true})
	if u.State() != UpdateAvailable {
		t.Fatalf("state %s", u.State())
	}
	u = updateDialog("1.0.0", "")
	u.Drain()
	u.Update(UpdateChecked{Installed: "1.0.0"})
	if u.State() != UpdateCurrent {
		t.Fatalf("state %s", u.State())
	}
	u = updateDialog("", "2.0.0") // installed unknown: ask the executable
	if em := u.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffUpdateCheck {
		t.Fatalf("effects %+v", em.Effects)
	}
	u.Update(UpdateChecked{Installed: "1.5.0", Latest: "2.0.0", Available: true})
	if u.State() != UpdateAvailable || !strings.Contains(plain(u.Render(60, 14)), "1.5.0") {
		t.Fatal("installed version not learned")
	}
}

func TestUpdateDialogInstallSuccess(t *testing.T) {
	u := updateDialog("1.0.0", "1.1.0")
	u.Key(key("enter"))
	if u.State() != UpdateInstalling {
		t.Fatalf("state %s", u.State())
	}
	if em := u.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffUpdateStart {
		t.Fatalf("effects %+v", em.Effects)
	}
	u.Update(UpdateLine{Line: "downloading"})
	if em := u.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffUpdateNext {
		t.Fatalf("effects %+v", em.Effects)
	}
	if !strings.Contains(plain(u.Render(60, 14)), "downloading") {
		t.Fatal("output line not shown")
	}
	u.Update(UpdateExited{Code: 0})
	if u.State() != UpdateInstalled {
		t.Fatalf("state %s", u.State())
	}
	text := plain(u.Render(60, 14))
	if !strings.Contains(text, "Restart") || !strings.Contains(text, "Skip") {
		t.Fatalf("no Restart and Skip:\n%s", text)
	}
	if r := u.Key(key("s")); !r.Accepted {
		t.Fatal("skip")
	} else if _, ok := r.Value.(UpdateSkip); !ok {
		t.Fatalf("skip value %T", r.Value)
	}
	if r := u.Key(key("enter")); r.Value != (UpdateRestart{}) {
		t.Fatalf("restart value %v", r.Value)
	}
}

func TestUpdateDialogFailureShowsLastTenLinesAndRetries(t *testing.T) {
	u := updateDialog("1.0.0", "1.1.0")
	u.Key(key("enter"))
	u.Drain()
	for i := 1; i <= 15; i++ {
		u.Update(UpdateLine{Line: "line " + string(rune('A'+i-1))})
	}
	u.Update(UpdateExited{Code: 2, Err: "exit 2"})
	if u.State() != UpdateFailed {
		t.Fatalf("state %s", u.State())
	}
	rows := u.Render(60, 20)
	text := plain(rows)
	if strings.Contains(text, "line E") || !strings.Contains(text, "line F") || !strings.Contains(text, "line O") {
		t.Fatalf("not the last 10 lines:\n%s", text)
	}
	if !strings.Contains(strings.Join(rows, ""), "\x1b[38;2;") {
		t.Fatal("no color on failure lines")
	}
	if !strings.Contains(text, "Retry") {
		t.Fatal("no Retry")
	}
	u.Drain()
	u.Key(key("enter"))
	if u.State() != UpdateInstalling {
		t.Fatalf("retry state %s", u.State())
	}
	if em := u.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffUpdateStart {
		t.Fatalf("effects %+v", em.Effects)
	}
}

func TestUpdateDialogEscapeClosesButNotWhileInstalling(t *testing.T) {
	u := updateDialog("1.0.0", "1.1.0")
	if r := u.Key(key("esc")); !r.Done {
		t.Fatal("esc does not close")
	}
	u = updateDialog("1.0.0", "1.1.0")
	u.Key(key("enter"))
	if r := u.Key(key("esc")); r.Done {
		t.Fatal("esc closes during install")
	}
}

func TestExecProcMergesOutputAndReportsExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	p, err := execProc(context.Background(), "sh", "-c", "echo out; echo err >&2; exit 3")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for l := range p.Lines() {
		lines = append(lines, l)
	}
	code, err := p.Wait()
	if err != nil || code != 3 {
		t.Fatalf("code %d err %v", code, err)
	}
	if got := strings.Join(lines, ","); got != "out,err" && got != "err,out" {
		t.Fatalf("lines %q", got)
	}
	if _, err := execProc(context.Background(), "/no/such/binary"); err == nil {
		t.Fatal("missing binary started")
	}
}

// ---- theme lock dialog (21.107) ----

func TestThemeLockMarksCurrentAndPicks(t *testing.T) {
	d := NewThemeLock("light", PainterFor("dark"))
	text := plain(d.Render(40, 8))
	if !strings.Contains(text, "● Light") || strings.Contains(text, "● Auto") || strings.Contains(text, "● Dark") {
		t.Fatalf("mark:\n%s", text)
	}
	if d.Cursor() != 1 {
		t.Fatalf("cursor %d", d.Cursor())
	}
	d.Key(key("down"))
	r := d.Key(key("enter"))
	p, ok := r.Value.(ThemeLockPick)
	if !ok || !r.Accepted || p.Stored != "dark" {
		t.Fatalf("pick %+v", r)
	}
	if auto := NewThemeLock("system", PainterFor("dark")); !strings.Contains(plain(auto.Render(40, 8)), "● Auto") {
		t.Fatal("system not shown as Auto")
	}
	if auto := NewThemeLock("", PainterFor("dark")); !strings.Contains(plain(auto.Render(40, 8)), "● Auto") {
		t.Fatal("empty not shown as Auto")
	}
	if r := d.Key(key("esc")); !r.Done || r.Accepted {
		t.Fatal("esc")
	}
	d = NewThemeLock("dark", PainterFor("dark"))
	if r := d.Mouse(dialogs.Mouse{Y: 1}); !r.Accepted || r.Value.(ThemeLockPick).Pref != "auto" {
		t.Fatalf("click %+v", r)
	}
	var _ store.DialogKind = KindThemeLock
}
