package format

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/proc"
)

// DefaultTimeout bounds one formatter run.
const DefaultTimeout = 10 * time.Second

// logLimit caps the formatter output kept for a failure log line.
const logLimit = 2048

// Runner formats files of one project after the agent changes them.
type Runner struct {
	// Root is the project root; formatters run in it and relative paths are
	// taken from it.
	Root string
	// List returns the formatters on offer, in order. Nil or empty runs none.
	List func() []Formatter
	// Timeout bounds each formatter run; zero uses DefaultTimeout. When it
	// passes, the formatter's whole process group is killed.
	Timeout time.Duration
	// Env returns the server environment; nil uses os.Environ.
	Env func() []string
	// Logger receives failures; nil uses the standard logger.
	Logger *log.Logger
}

// Format runs the formatters of r.List that match path, in list order, and
// stops at the first one that exits 0. A failure is logged and the next
// matching formatter is tried. It reports whether one succeeded. The file is
// never restored: what a failed formatter leaves stays.
func (r *Runner) Format(ctx context.Context, path string) bool {
	if r == nil || r.List == nil || path == "" {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.Root, path)
	}
	for _, f := range r.List() {
		if !Matches(f, path) {
			continue
		}
		argv := f.Argv(r.Root)
		if len(argv) == 0 {
			continue
		}
		err := r.run(ctx, f, argv, path)
		if err == nil {
			return true
		}
		r.logf("format: %s on %s failed: %v", f.Name, path, err)
		if ctx.Err() != nil {
			return false
		}
	}
	return false
}

// Matches reports whether the file name of path ends with one of the
// extensions of f. The check is case-sensitive and allows endings with
// several dots, like ".html.erb".
func Matches(f Formatter, path string) bool {
	name := filepath.Base(path)
	for _, ext := range f.Extensions {
		if ext != "" && strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func (r *Runner) run(ctx context.Context, f Formatter, argv []string, path string) error {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := make([]string, len(argv))
	for i, a := range argv {
		args[i] = strings.ReplaceAll(a, FileToken, path)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = r.Root
	env := r.environ()
	for k, v := range f.Environment {
		env = append(env, k+"="+v) // a later entry wins over the server's
	}
	cmd.Env = env
	var out capped
	cmd.Stdout, cmd.Stderr = &out, &out
	groupKill(cmd)
	// A child that keeps the output pipe open must not hold Wait forever.
	cmd.WaitDelay = time.Second
	proc.Hide(cmd)
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("timed out after " + timeout.String())
	}
	if err != nil {
		if text := strings.TrimSpace(out.String()); text != "" {
			return errors.New(err.Error() + ": " + text)
		}
		return err
	}
	return nil
}

func (r *Runner) environ() []string {
	if r.Env != nil {
		return slices.Clone(r.Env())
	}
	return os.Environ()
}

func (r *Runner) logf(format string, args ...any) {
	if r.Logger != nil {
		r.Logger.Printf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// capped keeps the first logLimit bytes written to it.
type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := logLimit - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// Source returns a List function for a Runner. It resolves setting against
// the built-ins and runs detection for root, and keeps the result until the
// setting changes or ttl passes, so detection commands do not run on every
// edit. It returns nil while the setting leaves formatting off.
func Source(root string, setting func() *config.Formatters, builtins []Formatter, ttl time.Duration) func() []Formatter {
	var (
		mu      sync.Mutex
		key     string
		at      time.Time
		list    []Formatter
		started bool
	)
	return func() []Formatter {
		s := setting()
		if s == nil || !s.Enabled {
			return nil
		}
		raw, _ := json.Marshal(s)
		mu.Lock()
		defer mu.Unlock()
		if started && string(raw) == key && time.Since(at) < ttl {
			return list
		}
		list = Available(Resolve(s, builtins), root)
		key, at, started = string(raw), time.Now(), true
		return list
	}
}
