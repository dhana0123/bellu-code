// Package shell keeps background shell commands: their processes, a
// file-backed output stream read by logical cursor, and the completion
// notice sent to the owning session.
package shell

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/proc"
)

// Status is the lifecycle state of a background shell.
type Status string

const (
	StatusRunning Status = "running"
	StatusExited  Status = "exited"
	StatusKilled  Status = "killed"
)

const (
	// DisplayLimit caps the output file.
	DisplayLimit = 1 << 20
	// ReadLimit caps one Output call.
	ReadLimit = 256 << 10
	// NoticeLimit caps the output embedded in the completion notice.
	NoticeLimit = 50 << 10
	// KillGrace is the time between SIGTERM and SIGKILL.
	KillGrace = time.Second
	// ExitedTTL is how long an exited shell stays listed.
	ExitedTTL = time.Hour
	// ExitedPerSession caps the exited shells kept per session.
	ExitedPerSession = 50

	janitorEvery = time.Minute
)

// ErrNotFound reports an unknown shell id.
var ErrNotFound = errors.New("shell not found")

// Info describes one background shell.
type Info struct {
	ID         string     `json:"id"`
	PID        int        `json:"pid"`
	Command    string     `json:"command"`
	Workdir    string     `json:"workdir"`
	SessionID  string     `json:"session_id"`
	Status     Status     `json:"status"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	Started    time.Time  `json:"started"`
	Ended      *time.Time `json:"ended,omitempty"`
	OutputFile string     `json:"output_file"` // shown to the agent only
	Size       int64      `json:"size"`
}

// Output is one page of a shell's output.
type Output struct {
	Output    string `json:"output"`
	Cursor    int64  `json:"cursor"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

// Spec describes a command to run in the background.
type Spec struct {
	Command   string
	Workdir   string
	SessionID string
	Env       []string // added to the process environment (KEY=VALUE)
	Shell     string   // shell executable
	Args      []string // arguments before the command string
	// Timeout stops the command (state aborted); zero means none.
	Timeout time.Duration
	// Done and Stop are used by Adopt. Done delivers the result of the
	// Wait the caller already runs; Stop asks the process to end (it
	// defaults to cmd.Cancel).
	Done <-chan error
	Stop func()
}

// Redirector is implemented by the writer an adopted command writes to.
// Adopt calls Redirect with the output file writer so later output goes
// to the registry.
type Redirector interface{ Redirect(w io.Writer) }

// Notifier delivers the completion text to a session.
type Notifier func(ctx context.Context, sessionID, text string, n session.Notice) error

type entry struct {
	info    Info
	out     *outFile
	stop    func()
	killed  bool // Kill was called
	timeout bool // the timeout fired
	removed bool // KillSession or CloseAll took it
	notify  bool // notifier already called
	ended   time.Time
}

// Registry owns the background shells of one server.
type Registry struct {
	dir     string
	dirPath string
	bus     *event.Bus
	notify  Notifier
	now     func() time.Time

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	byID   map[string]*entry
	closed bool
	wg     sync.WaitGroup
	done   chan struct{}
}

// New builds a registry. dir is the parent of the per-server temp dir (empty
// uses the system temp dir). bus and notify may be nil.
func New(dir string, bus *event.Bus, notify Notifier) *Registry {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Registry{
		dir: dir, bus: bus, notify: notify, now: time.Now,
		ctx: ctx, cancel: cancel,
		byID: map[string]*entry{}, done: make(chan struct{}),
	}
	go r.janitor()
	if bus != nil {
		go r.watchDeleted(bus)
	}
	return r
}

// SetNotifier sets the completion notifier. Shells that end afterwards use it.
func (r *Registry) SetNotifier(n Notifier) {
	r.mu.Lock()
	r.notify = n
	r.mu.Unlock()
}

// watchDeleted kills the shells of every session the bus reports deleted.
func (r *Registry) watchDeleted(bus *event.Bus) {
	for {
		sub := bus.Subscribe()
		for open := true; open; {
			select {
			case <-r.done:
				sub.Close()
				return
			case ev, ok := <-sub.C:
				if !ok {
					open = false // queue overflowed; subscribe again
					break
				}
				if ev.Type != event.TypeSessionDeleted {
					continue
				}
				var d struct {
					SessionID string `json:"session_id"`
				}
				if json.Unmarshal(ev.Data, &d) == nil && d.SessionID != "" {
					r.KillSession(d.SessionID)
				}
			}
		}
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	return "shl_" + strings.ToLower(s[:12])
}

// tempDir creates the per-server directory on first use. Callers hold r.mu.
func (r *Registry) tempDir() (string, error) {
	if r.dirPath != "" {
		return r.dirPath, nil
	}
	p, err := os.MkdirTemp(r.dir, "bellu-shell-")
	if err != nil {
		return "", err
	}
	r.dirPath = p
	return p, nil
}

// Start launches the command as a background shell.
func (r *Registry) Start(_ context.Context, spec Spec) (Info, error) {
	e, err := r.create(spec)
	if err != nil {
		return Info{}, err
	}
	ctx, cancel := context.WithCancel(r.ctx)
	cmd := exec.CommandContext(ctx, spec.Shell, append(append([]string{}, spec.Args...), spec.Command)...)
	cmd.Dir = spec.Workdir
	cmd.Env = append(os.Environ(), spec.Env...)
	cmd.Stdout = e.out
	cmd.Stderr = e.out
	ConfigureProcess(cmd)
	cmd.WaitDelay = KillGrace + time.Second
	proc.Hide(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		r.discard(e)
		return Info{}, err
	}
	e.stop = cancel
	return r.launch(e, cmd, spec, func() error { return cmd.Wait() })
}

// Adopt takes over a started command whose caller already waits on it
// (spec.Done). head holds the output written so far.
func (r *Registry) Adopt(spec Spec, cmd *exec.Cmd, head []byte) (Info, error) {
	if cmd == nil || cmd.Process == nil {
		return Info{}, errors.New("shell: command not started")
	}
	e, err := r.create(spec)
	if err != nil {
		return Info{}, err
	}
	if _, err := e.out.Write(head); err != nil {
		r.discard(e)
		return Info{}, err
	}
	if rd, ok := cmd.Stdout.(Redirector); ok {
		rd.Redirect(e.out)
	}
	e.stop = spec.Stop
	if e.stop == nil {
		e.stop = func() {
			if cmd.Cancel != nil {
				_ = cmd.Cancel()
			} else {
				_ = cmd.Process.Kill()
			}
		}
	}
	wait := func() error {
		if spec.Done != nil {
			return <-spec.Done
		}
		return cmd.Wait()
	}
	return r.launch(e, cmd, spec, wait)
}

// create registers an entry with its output file; the process comes next.
func (r *Registry) create(spec Spec) (*entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("shell registry closed")
	}
	dir, err := r.tempDir()
	if err != nil {
		return nil, err
	}
	id := newID()
	path := filepath.Join(dir, id+".log")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	e := &entry{
		info: Info{ID: id, Command: spec.Command, Workdir: spec.Workdir, SessionID: spec.SessionID,
			Status: StatusRunning, Started: r.now(), OutputFile: path},
		out: &outFile{f: f},
	}
	r.byID[id] = e
	return e, nil
}

// discard drops an entry that never ran.
func (r *Registry) discard(e *entry) {
	r.mu.Lock()
	delete(r.byID, e.info.ID)
	r.mu.Unlock()
	e.out.close(true, e.info.OutputFile)
}

func (r *Registry) launch(e *entry, cmd *exec.Cmd, spec Spec, wait func() error) (Info, error) {
	r.mu.Lock()
	e.info.PID = cmd.Process.Pid
	r.evictLocked(e.info.SessionID, e.info.ID)
	info := r.snapshotLocked(e)
	r.wg.Add(1)
	r.mu.Unlock()
	r.publish(event.TypeShellStarted, info)

	var timer *time.Timer
	if spec.Timeout > 0 {
		timer = time.AfterFunc(spec.Timeout, func() {
			r.mu.Lock()
			if e.info.Status != StatusRunning || e.removed {
				r.mu.Unlock()
				return
			}
			e.timeout = true
			stop := e.stop
			r.mu.Unlock()
			stop()
		})
	}
	go func() {
		defer r.wg.Done()
		err := wait()
		if timer != nil {
			timer.Stop()
		}
		r.finish(e, cmd, err)
	}()
	return info, nil
}

func (r *Registry) finish(e *entry, cmd *exec.Cmd, waitErr error) {
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			code = ee.ExitCode()
		} else if waitErr == nil {
			code = 0
		}
	}
	e.out.flush()

	r.mu.Lock()
	now := r.now()
	e.ended = now
	e.info.Ended = &now
	e.info.ExitCode = &code
	aborted := e.killed || e.timeout
	if aborted {
		e.info.Status = StatusKilled
	} else {
		e.info.Status = StatusExited
	}
	removed := e.removed
	notify := r.notify
	send := !removed && !e.notify && notify != nil
	if send {
		e.notify = true
	}
	info := r.snapshotLocked(e)
	r.mu.Unlock()

	if removed {
		e.out.close(true, e.info.OutputFile)
		return
	}
	r.publish(event.TypeShellExited, info)
	if !send {
		return
	}
	state := session.OutcomeCompleted
	switch {
	case aborted:
		state = session.OutcomeAborted
	case code != 0:
		state = session.OutcomeFailed
	}
	tail := e.out.tail(NoticeLimit)
	err := notify(context.Background(), info.SessionID, NoticeText(info, tail),
		session.Notice{Source: "shell", State: state, SessionID: info.SessionID})
	if err != nil {
		slog.Warn("shell: notify failed", "shell", info.ID, "err", err)
	}
}

// snapshotLocked copies the entry's Info with the current size.
func (r *Registry) snapshotLocked(e *entry) Info {
	i := e.info
	i.Size = e.out.size()
	return i
}

type eventData struct {
	ID        string `json:"id"`
	PID       int    `json:"pid"`
	Command   string `json:"command"`
	Workdir   string `json:"workdir"`
	SessionID string `json:"session_id"`
	Status    Status `json:"status"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	Started   int64  `json:"started"`
	Ended     *int64 `json:"ended,omitempty"`
	Size      int64  `json:"size"`
}

func (r *Registry) publish(typ string, i Info) {
	if r.bus == nil {
		return
	}
	d := eventData{ID: i.ID, PID: i.PID, Command: i.Command, Workdir: i.Workdir, SessionID: i.SessionID,
		Status: i.Status, ExitCode: i.ExitCode, Started: i.Started.UnixMilli(), Size: i.Size}
	if i.Ended != nil {
		ms := i.Ended.UnixMilli()
		d.Ended = &ms
	}
	if _, err := r.bus.PublishJSON(typ, d); err != nil {
		slog.Warn("shell: publish failed", "type", typ, "err", err)
	}
}

// List returns the shells of a session (all shells when sessionID is empty),
// oldest first.
func (r *Registry) List(sessionID string) []Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Info{}
	for _, e := range r.byID {
		if sessionID == "" || e.info.SessionID == sessionID {
			out = append(out, r.snapshotLocked(e))
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if !out[a].Started.Equal(out[b].Started) {
			return out[a].Started.Before(out[b].Started)
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// Get returns one shell.
func (r *Registry) Get(id string) (Info, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byID[id]
	if !ok {
		return Info{}, ErrNotFound
	}
	return r.snapshotLocked(e), nil
}

// Output reads a page of output. A nil cursor reads the last limit bytes.
func (r *Registry) Output(id string, cursor *int64, limit int) (Output, error) {
	r.mu.Lock()
	e, ok := r.byID[id]
	r.mu.Unlock()
	if !ok {
		return Output{}, ErrNotFound
	}
	if limit < 1 || limit > ReadLimit {
		limit = ReadLimit
	}
	return e.out.read(cursor, limit), nil
}

// Kill stops a running shell: SIGTERM to its group, SIGKILL after KillGrace.
// It does nothing for an exited shell.
func (r *Registry) Kill(id string) error {
	r.mu.Lock()
	e, ok := r.byID[id]
	if !ok {
		r.mu.Unlock()
		return ErrNotFound
	}
	if e.info.Status != StatusRunning {
		r.mu.Unlock()
		return nil
	}
	e.killed = true
	stop := e.stop
	r.mu.Unlock()
	if stop != nil {
		stop()
	}
	return nil
}

// KillSession kills and removes every shell of a session without notice.
func (r *Registry) KillSession(sessionID string) {
	r.mu.Lock()
	var stops []func()
	var gone []*entry
	for id, e := range r.byID {
		if e.info.SessionID != sessionID {
			continue
		}
		e.removed = true
		delete(r.byID, id)
		if e.info.Status == StatusRunning {
			stops = append(stops, e.stop)
		} else {
			gone = append(gone, e)
		}
	}
	r.mu.Unlock()
	for _, s := range stops {
		if s != nil {
			s()
		}
	}
	for _, e := range gone {
		e.out.close(true, e.info.OutputFile)
	}
}

// CloseAll kills every shell, removes the output files and the temp dir, and
// stops the janitor. It sends no notices.
func (r *Registry) CloseAll() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	var gone []*entry
	var stops []func()
	for id, e := range r.byID {
		e.removed = true
		delete(r.byID, id)
		if e.info.Status != StatusRunning {
			gone = append(gone, e)
		} else if e.stop != nil {
			stops = append(stops, e.stop)
		}
	}
	dir := r.dirPath
	r.mu.Unlock()
	close(r.done)
	r.cancel() // cancels every Start command
	for _, s := range stops {
		s()
	}
	r.wg.Wait()
	for _, e := range gone {
		e.out.close(true, e.info.OutputFile)
	}
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (r *Registry) janitor() {
	t := time.NewTicker(janitorEvery)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			r.sweep()
		}
	}
}

// sweep removes exited shells older than ExitedTTL.
func (r *Registry) sweep() {
	r.mu.Lock()
	cut := r.now().Add(-ExitedTTL)
	var gone []*entry
	for id, e := range r.byID {
		if e.info.Status != StatusRunning && e.ended.Before(cut) {
			delete(r.byID, id)
			gone = append(gone, e)
		}
	}
	r.mu.Unlock()
	for _, e := range gone {
		e.out.close(true, e.info.OutputFile)
	}
}

// evictLocked drops the oldest exited shells of a session beyond
// ExitedPerSession. keep is never evicted.
func (r *Registry) evictLocked(sessionID, keep string) {
	var exited []*entry
	for _, e := range r.byID {
		if e.info.SessionID == sessionID && e.info.Status != StatusRunning && e.info.ID != keep {
			exited = append(exited, e)
		}
	}
	if len(exited) <= ExitedPerSession {
		return
	}
	sort.Slice(exited, func(a, b int) bool { return exited[a].ended.Before(exited[b].ended) })
	for _, e := range exited[:len(exited)-ExitedPerSession] {
		delete(r.byID, e.info.ID)
		go e.out.close(true, e.info.OutputFile)
	}
}

// NoticeText builds the completion text sent to the session. tail is cut to
// NoticeLimit bytes at a rune boundary, keeping the end.
func NoticeText(info Info, tail string) string {
	if len(tail) > NoticeLimit {
		tail = tail[len(tail)-NoticeLimit:]
		for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
			tail = tail[1:]
		}
	}
	code := "unknown"
	if info.ExitCode != nil {
		code = fmt.Sprint(*info.ExitCode)
	}
	head := "Background shell finished."
	if info.Status == StatusKilled {
		head = "Background shell stopped."
	}
	return fmt.Sprintf("%s\nShell ID: %s\nCommand: %s\nExit code: %s\nOutput (last %d bytes):\n%s",
		head, info.ID, info.Command, code, len(tail), tail)
}
