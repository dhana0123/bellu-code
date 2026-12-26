package term

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

var testPNG = append(append([]byte{}, pngMagic...), []byte("IHDR-data")...)

type fakeClip struct {
	have  map[string]bool
	out   map[string][]byte // key: name
	err   map[string]error
	calls []string
}

func (f *fakeClip) env(goos string, getenv map[string]string) ClipReadEnv {
	return ClipReadEnv{
		GOOS:   goos,
		Getenv: func(k string) string { return getenv[k] },
		LookPath: func(n string) (string, error) {
			if f.have[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("not found")
		},
		Run: func(_ context.Context, name string, args []string) ([]byte, error) {
			f.calls = append(f.calls, name+" "+strings.Join(args, " "))
			if e := f.err[name]; e != nil {
				return nil, e
			}
			return f.out[name], nil
		},
	}
}

func TestReadClipboardImageLinuxCommands(t *testing.T) {
	f := &fakeClip{have: map[string]bool{"wl-paste": true, "xclip": true}, out: map[string][]byte{"wl-paste": testPNG}}
	img, err := ReadClipboardImage(f.env("linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}))
	if err != nil || string(img) != string(testPNG) {
		t.Fatalf("img %q err %v", img, err)
	}
	if len(f.calls) != 1 || f.calls[0] != "wl-paste --type image/png" {
		t.Fatalf("calls %v", f.calls)
	}
	// Without Wayland the X11 command is used.
	f = &fakeClip{have: map[string]bool{"wl-paste": true, "xclip": true}, out: map[string][]byte{"xclip": testPNG}}
	if _, err := ReadClipboardImage(f.env("linux", nil)); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "xclip -selection clipboard -t image/png -o" {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestReadClipboardImageFallsThroughAndReportsNoImage(t *testing.T) {
	f := &fakeClip{
		have: map[string]bool{"wl-paste": true, "xclip": true},
		err:  map[string]error{"wl-paste": errors.New("no image/png offered")},
		out:  map[string][]byte{"xclip": []byte("plain text, not a png")},
	}
	_, err := ReadClipboardImage(f.env("linux", map[string]string{"WAYLAND_DISPLAY": "w"}))
	if !errors.Is(err, ErrNoClipboardImage) {
		t.Fatalf("err %v", err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("both commands should run: %v", f.calls)
	}
}

func TestReadClipboardImageNoCommand(t *testing.T) {
	f := &fakeClip{have: map[string]bool{}}
	if _, err := ReadClipboardImage(f.env("linux", nil)); !errors.Is(err, ErrNoClipboardReader) {
		t.Fatalf("err %v", err)
	}
	if _, err := ReadClipboard(f.env("darwin", nil)); !errors.Is(err, ErrNoClipboardReader) {
		t.Fatalf("clipboard err %v", err)
	}
}

func TestReadClipboardImageDarwinAndWindowsDecoders(t *testing.T) {
	f := &fakeClip{have: map[string]bool{"osascript": true}, out: map[string][]byte{
		"osascript": []byte("«data PNGf" + strings.ToUpper(hex.EncodeToString(testPNG)) + "»\n"),
	}}
	img, err := ReadClipboardImage(f.env("darwin", nil))
	if err != nil || string(img) != string(testPNG) {
		t.Fatalf("osascript: %q %v", img, err)
	}
	f = &fakeClip{have: map[string]bool{"pngpaste": true, "osascript": true}, out: map[string][]byte{"pngpaste": testPNG}}
	if _, err := ReadClipboardImage(f.env("darwin", nil)); err != nil || len(f.calls) != 1 || f.calls[0] != "pngpaste -" {
		t.Fatalf("pngpaste: %v %v", err, f.calls)
	}
	f = &fakeClip{have: map[string]bool{"powershell": true}, out: map[string][]byte{
		"powershell": []byte(base64.StdEncoding.EncodeToString(testPNG)),
	}}
	img, err = ReadClipboardImage(f.env("windows", nil))
	if err != nil || string(img) != string(testPNG) || !strings.Contains(f.calls[0], "Clipboard]::GetImage") {
		t.Fatalf("powershell: %q %v %v", img, err, f.calls)
	}
}

func TestReadClipboardPrefersTextThenImage(t *testing.T) {
	f := &fakeClip{have: map[string]bool{"xclip": true}, out: map[string][]byte{"xclip": []byte("hello")}}
	c, err := ReadClipboard(f.env("linux", nil))
	if err != nil || c.Text != "hello" || c.Image != nil {
		t.Fatalf("%+v %v", c, err)
	}
	// An image-only clipboard makes the text command fail, so the image is read.
	calls := 0
	env := f.env("linux", nil)
	env.Run = func(_ context.Context, name string, args []string) ([]byte, error) {
		calls++
		if strings.Contains(strings.Join(args, " "), "image/png") {
			return testPNG, nil
		}
		return nil, errors.New("target STRING not available")
	}
	c, err = ReadClipboard(env)
	if err != nil || c.Text != "" || string(c.Image) != string(testPNG) {
		t.Fatalf("%+v %v", c, err)
	}
	// Binary "text" is not text.
	env.Run = func(_ context.Context, name string, args []string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "image/png") {
			return testPNG, nil
		}
		return []byte{0x89, 'P', 0, 'G'}, nil
	}
	if c, err = ReadClipboard(env); err != nil || c.Text != "" || c.Image == nil {
		t.Fatalf("binary text: %+v %v", c, err)
	}
}

func TestReadClipboardTimeout(t *testing.T) {
	f := &fakeClip{have: map[string]bool{"xclip": true}}
	env := f.env("linux", nil)
	env.Timeout = 20 * time.Millisecond
	env.Run = func(ctx context.Context, name string, args []string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	start := time.Now()
	_, err := ReadClipboardImage(env)
	if err == nil || errors.Is(err, ErrNoClipboardImage) || time.Since(start) > time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestClipImageName(t *testing.T) {
	if got := ClipImageName(time.Unix(1700000000, 5)); got != "clipboard-1700000000.png" {
		t.Fatal(got)
	}
}
