package term

import (
	"context"
	"errors"
	"testing"
)

type openCall struct {
	name string
	args []string
}

func openPathEnv(goos string, have bool, runErr error, calls *[]openCall) OpenEnv {
	return OpenEnv{
		GOOS: goos,
		LookPath: func(n string) (string, error) {
			if !have {
				return "", errors.New("not found")
			}
			return "/bin/" + n, nil
		},
		Run: func(_ context.Context, name string, args []string) error {
			*calls = append(*calls, openCall{name, args})
			return runErr
		},
	}
}

func TestOpenPathUsesThePlatformOpenerWithThePathOnly(t *testing.T) {
	for goos, want := range map[string]string{"linux": "xdg-open", "darwin": "open", "windows": "explorer"} {
		var calls []openCall
		if err := OpenPath(openPathEnv(goos, true, nil, &calls), "/a b/$(x);y"); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 || calls[0].name != want || len(calls[0].args) != 1 || calls[0].args[0] != "/a b/$(x);y" {
			t.Fatalf("%s: %+v", goos, calls)
		}
	}
}

func TestOpenPathErrors(t *testing.T) {
	var calls []openCall
	if err := OpenPath(openPathEnv("linux", false, nil, &calls), "/x"); !errors.Is(err, ErrNoOpener) || len(calls) != 0 {
		t.Fatalf("missing opener: %v", err)
	}
	boom := errors.New("boom")
	if err := OpenPath(openPathEnv("linux", true, boom, &calls), "/x"); !errors.Is(err, boom) {
		t.Fatalf("run error: %v", err)
	}
	for _, p := range []string{"", "  ", "-rf", "a\x00b"} {
		calls = nil
		if err := OpenPath(openPathEnv("linux", true, nil, &calls), p); !errors.Is(err, ErrBadPath) || len(calls) != 0 {
			t.Fatalf("path %q: %v", p, err)
		}
	}
}

func TestOpenPathHasATimeout(t *testing.T) {
	var deadline bool
	env := openPathEnv("linux", true, nil, new([]openCall))
	env.Run = func(ctx context.Context, _ string, _ []string) error {
		_, deadline = ctx.Deadline()
		return nil
	}
	if err := OpenPath(env, "/x"); err != nil || !deadline {
		t.Fatalf("deadline %v err %v", deadline, err)
	}
}

func TestOpenerFound(t *testing.T) {
	var c []openCall
	if !OpenerFound(openPathEnv("darwin", true, nil, &c)) || OpenerFound(openPathEnv("darwin", false, nil, &c)) {
		t.Fatal("found")
	}
}
