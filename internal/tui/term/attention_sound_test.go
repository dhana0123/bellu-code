package term

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestEmbeddedSoundsAreSmallValidWAVFiles(t *testing.T) {
	for _, ev := range SoundEvents() {
		b, err := SoundData(ev)
		if err != nil {
			t.Fatalf("%s: %v", ev, err)
		}
		if len(b) > 20*1024 {
			t.Errorf("%s is %d bytes, over 20 KB", ev, len(b))
		}
		if len(b) <= 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
			t.Fatalf("%s is not a WAV file", ev)
		}
		if int(binary.LittleEndian.Uint32(b[40:])) != len(b)-44 {
			t.Errorf("%s: data size does not match the file", ev)
		}
	}
	if _, err := SoundData("nope"); err == nil {
		t.Fatal("unknown event has a sound")
	}
}

func TestScaleVolume(t *testing.T) {
	b, _ := SoundData(SoundDone)
	peak := func(w []byte) int {
		p := 0
		for i := 44; i+1 < len(w); i += 2 {
			s := int(int16(binary.LittleEndian.Uint16(w[i:])))
			if s < 0 {
				s = -s
			}
			p = max(p, s)
		}
		return p
	}
	full, half, mute := peak(ScaleVolume(b, 1)), peak(ScaleVolume(b, 0.5)), peak(ScaleVolume(b, 0))
	if full != peak(b) || half < full/2-1 || half > full/2+1 || mute != 0 {
		t.Fatalf("peaks full=%d half=%d mute=%d orig=%d", full, half, mute, peak(b))
	}
	if peak(ScaleVolume(b, 7)) != full || peak(ScaleVolume(b, -1)) != 0 {
		t.Fatal("volume is not clamped to 0..1")
	}
	if got := ScaleVolume([]byte("not a wav file at all"), 0.5); string(got) != "not a wav file at all" {
		t.Fatal("a foreign file was changed")
	}
}

type fakeExec struct {
	have  map[string]bool
	fail  map[string]bool
	calls []string
	files [][]byte
}

func (f *fakeExec) look(name string) (string, error) {
	if f.have[name] {
		return "/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeExec) run(_ context.Context, path string, args ...string) error {
	f.calls = append(f.calls, path+" "+strings.Join(args, " "))
	name := path[strings.LastIndexByte(path, '/')+1:]
	file := args[len(args)-1]
	if name == "powershell" {
		file = "ps"
	} else if b, err := os.ReadFile(file); err == nil {
		f.files = append(f.files, b)
	}
	if f.fail[name] {
		return errors.New("exit status 1")
	}
	return nil
}

func TestPlayUsesThePlatformPlayer(t *testing.T) {
	cases := []struct {
		goos string
		have []string
		want string
	}{
		{"darwin", []string{"afplay"}, "/bin/afplay "},
		{"linux", []string{"paplay", "aplay"}, "/bin/paplay "},
		{"linux", []string{"aplay"}, "/bin/aplay -q "},
		{"windows", []string{"powershell"}, "/bin/powershell -NoProfile"},
	}
	for _, c := range cases {
		f := &fakeExec{have: map[string]bool{}}
		for _, h := range c.have {
			f.have[h] = true
		}
		var bell bytes.Buffer
		p := SoundPlayer{GOOS: c.goos, LookPath: f.look, Run: f.run, TempDir: t.TempDir(), Bell: &bell}
		if !p.Play(SoundPermission, 0.5) {
			t.Fatalf("%s: not played", c.goos)
		}
		if len(f.calls) != 1 || !strings.HasPrefix(f.calls[0], c.want) {
			t.Fatalf("%s: calls %q, want prefix %q", c.goos, f.calls, c.want)
		}
		if bell.Len() != 0 {
			t.Fatalf("%s: bell sent although the player worked", c.goos)
		}
	}
}

func TestPlayScalesTheFileAndRemovesIt(t *testing.T) {
	f := &fakeExec{have: map[string]bool{"paplay": true}}
	dir := t.TempDir()
	p := SoundPlayer{GOOS: "linux", LookPath: f.look, Run: f.run, TempDir: dir}
	if !p.Play(SoundDone, 0.25) {
		t.Fatal("not played")
	}
	orig, _ := SoundData(SoundDone)
	want := ScaleVolume(orig, 0.25)
	if len(f.files) != 1 || !bytes.Equal(f.files[0], want) {
		t.Fatal("the player did not get the file at volume 0.25")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("temporary files left: %v", ents)
	}
}

func TestPlayFallsBackToTheBell(t *testing.T) {
	for name, f := range map[string]*fakeExec{
		"no player":      {have: map[string]bool{}},
		"player fails":   {have: map[string]bool{"paplay": true, "aplay": true}, fail: map[string]bool{"paplay": true, "aplay": true}},
		"all fail first": {have: map[string]bool{"paplay": true}, fail: map[string]bool{"paplay": true}},
	} {
		var bell bytes.Buffer
		p := SoundPlayer{GOOS: "linux", LookPath: f.look, Run: f.run, TempDir: t.TempDir(), Bell: &bell}
		if p.Play(SoundError, 0.5) {
			t.Fatalf("%s: reported played", name)
		}
		if bell.String() != "\a" {
			t.Fatalf("%s: bell %q", name, bell.String())
		}
	}
	// The next player is tried when the first fails.
	f := &fakeExec{have: map[string]bool{"paplay": true, "aplay": true}, fail: map[string]bool{"paplay": true}}
	var bell bytes.Buffer
	p := SoundPlayer{GOOS: "linux", LookPath: f.look, Run: f.run, TempDir: t.TempDir(), Bell: &bell}
	if !p.Play(SoundQuestion, 1) || len(f.calls) != 2 || bell.Len() != 0 {
		t.Fatalf("calls %q bell %q", f.calls, bell.String())
	}
	// An unknown event rings the bell too; volume 0 plays nothing and stays silent.
	bell.Reset()
	if p.Play("nope", 1) || bell.String() != "\a" {
		t.Fatal("unknown event")
	}
	bell.Reset()
	if !p.Play(SoundDone, 0) || bell.Len() != 0 {
		t.Fatal("muted playback")
	}
}

func TestAttentionTitle(t *testing.T) {
	if got := AttentionTitle("Bellu Code"); got != "(!) Bellu Code" {
		t.Fatal(got)
	}
	if AttentionTitle("(!) x") != "(!) x" {
		t.Fatal("prefix doubled")
	}
	long := AttentionTitle(strings.Repeat("a", 200))
	if len([]rune(long)) != MaxTitleRunes || !strings.HasPrefix(long, AttentionPrefix) {
		t.Fatal("not cut")
	}
}
