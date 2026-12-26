package term

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"time"
)

// OpenTimeout bounds the platform opener.
const OpenTimeout = 5 * time.Second

// ErrNoOpener means the platform has no program that opens a URL.
var ErrNoOpener = errors.New("no browser command available")

// OpenEnv holds what OpenURL needs from the outside world.
type OpenEnv struct {
	GOOS     string
	LookPath func(string) (string, error)
	// Run starts the opener and waits for it; nil uses os/exec.
	Run func(ctx context.Context, name string, args []string) error
}

type openCmd struct {
	name string
	args func(u string) []string
}

func openCommands(goos string) []openCmd {
	switch goos {
	case "darwin":
		return []openCmd{{"open", func(u string) []string { return []string{u} }}}
	case "windows":
		return []openCmd{{"cmd", func(u string) []string { return []string{"/c", "start", "", u} }}}
	}
	return []openCmd{
		{"xdg-open", func(u string) []string { return []string{u} }},
		{"wslview", func(u string) []string { return []string{u} }},
	}
}

// OpenURL opens u in the default browser with the platform opener: xdg-open,
// open or start. Only http and https URLs are opened. The error is meant for
// the caller to fall back to showing the URL.
func OpenURL(env OpenEnv, u string) error {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return fmt.Errorf("not an http(s) URL: %q", u)
	}
	if env.LookPath == nil {
		env.LookPath = exec.LookPath
	}
	if env.Run == nil {
		env.Run = func(ctx context.Context, name string, args []string) error {
			return exec.CommandContext(ctx, name, args...).Run()
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), OpenTimeout)
	defer cancel()
	var last error = ErrNoOpener
	for _, c := range openCommands(env.GOOS) {
		if _, err := env.LookPath(c.name); err != nil {
			continue
		}
		if last = env.Run(ctx, c.name, c.args(u)); last == nil {
			return nil
		}
	}
	return last
}
