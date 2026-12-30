package term

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrBadPath means the path cannot be handed to a platform opener.
var ErrBadPath = errors.New("invalid path")

// OpenerName is the program that opens a folder or file on goos: xdg-open,
// open or explorer. Other systems use xdg-open.
func OpenerName(goos string) string {
	switch goos {
	case "darwin":
		return "open"
	case "windows":
		return "explorer"
	}
	return "xdg-open"
}

// OpenerFound reports whether the platform opener of env.GOOS is on the path.
func OpenerFound(env OpenEnv) bool {
	look := env.LookPath
	if look == nil {
		look = exec.LookPath
	}
	_, err := look(OpenerName(env.GOOS))
	return err == nil
}

// OpenPath opens a folder or file with the platform opener (xdg-open, open or
// explorer). The path is the only argument and no shell runs. The call is
// bounded by OpenTimeout. Unlike OpenURL it does not check for an http address.
// ErrNoOpener is returned when the opener is missing.
func OpenPath(env OpenEnv, path string) error {
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return fmt.Errorf("%w: %q", ErrBadPath, path)
	}
	if !filepath.IsAbs(path) && strings.HasPrefix(path, "-") {
		return fmt.Errorf("%w: %q", ErrBadPath, path) // would read as an option
	}
	if env.LookPath == nil {
		env.LookPath = exec.LookPath
	}
	if env.Run == nil {
		env.Run = func(ctx context.Context, name string, args []string) error {
			return exec.CommandContext(ctx, name, args...).Run()
		}
	}
	name := OpenerName(env.GOOS)
	if _, err := env.LookPath(name); err != nil {
		return ErrNoOpener
	}
	ctx, cancel := context.WithTimeout(context.Background(), OpenTimeout)
	defer cancel()
	err := env.Run(ctx, name, []string{path})
	var ee *exec.ExitError
	if env.GOOS == "windows" && errors.As(err, &ee) && ee.ExitCode() == 1 {
		return nil // explorer exits with 1 after it opened the folder
	}
	return err
}
