package belluscan

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/proc"
	"github.com/dhana0123/bellu-code/internal/redact"
	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/scanners/sandbox"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// Defaults (Req 32.4, 32.5).
const (
	DefaultTimeout     = 10 * time.Minute
	DefaultOutputCap   = 64 << 20
	DefaultReuseWindow = 15 * time.Second
	stderrLimit        = 4096
	versionTimeout     = 5 * time.Second
)

// Failure reasons recorded for a failed scan.
const (
	ReasonTimeout           = "timeout"
	ReasonOutputCap         = "output_cap"
	ReasonUnsupportedSchema = "unsupported_schema"
	ReasonUnavailable       = "unavailable"
	ReasonScannerError      = "scanner_error"
	ReasonUnparseable       = "unparseable_output"
	ReasonNetIsolation      = "net_isolation_failed"
)

// ErrUnavailable means the binary is missing or not executable (Req 32.14).
var ErrUnavailable = errors.New("belluscan: bellu-scan is unavailable")

// RunError is a failed bellu-scan run. Reason is one of the Reason* values.
type RunError struct {
	Reason string
	Msg    string
	Err    error
}

func (e *RunError) Error() string { return "belluscan: " + e.Reason + ": " + e.Msg }
func (e *RunError) Unwrap() error { return e.Err }

// Options configures a Coordinator.
type Options struct {
	// Binary resolves the bellu-scan executable on each run. Required. An
	// error means the scanner is unavailable.
	Binary func() (string, error)
	// RunDir holds the egress socket and the per-run scratch directories.
	RunDir string
	// Kinds are the enabled Kinds; their engines go to --engines.
	Kinds []scanners.Kind
	// BSKGURL and BSKGKey feed the vuln engine. BSKGKey is read at run time
	// and only ever goes into the child's environment.
	BSKGURL string
	BSKGKey func() string
	// DisableOSVFallback passes --no-osv-fallback and keeps api.osv.dev off
	// the allow-list (Req 32.17).
	DisableOSVFallback bool
	// VulnPlan, when set, is called once per run and decides the vulnerability
	// source of that run. basic drops the vuln engine (the SBOM engine still
	// runs), sends no BSKG URL and keeps api.osv.dev off the allow-list.
	// hosted and self_hosted use the URL and key of the plan, never fall back
	// to OSV and keep a source-specific advisory cache. nil keeps BSKGURL,
	// BSKGKey and DisableOSVFallback as they are.
	VulnPlan func(ctx context.Context) vulnsource.Plan
	// Offline passes --offline and starts no proxy.
	Offline bool
	// GitHistory passes --git-history on full and incremental runs of a root
	// that is a git work tree (has .git) when git is on PATH, so the secrets
	// engine also scans committed history (task 21.34, replaces the
	// secretscan history scan). Other roots get a normal scan, since
	// bellu-scan exits 2 for --git-history without git.
	GitHistory bool
	// Timeout and OutputCap default to 10 minutes and 64 MiB.
	Timeout   time.Duration
	OutputCap int64
	// ReuseWindow is how long a finished report is shared with later callers
	// for the same root (default 15 s), so the per-Kind jobs of one scan round
	// run bellu-scan once. Negative disables reuse.
	ReuseWindow time.Duration
	// IsolateNet requests network confinement: CLONE_NEWNET on Linux, a seatbelt profile on macOS (default: sandbox.EgressEnforced()).
	// Creation failure fails the run (all-or-nothing).
	IsolateNet *bool
	Logger     *slog.Logger

	// OnProgress receives each valid progress line that bellu-scan writes to
	// fd 3 (--progress). nil is a no-op and bellu-scan then runs without
	// --progress. Calls for one run are sequential, in stream order, and all
	// finish before the run returns.
	//
	// scanID is the cleaned absolute root path of the run, which is also the
	// single-flight key. A Coordinator runs once per root and the run is
	// shared by all callers (and by every per-Kind job of a scan round), so
	// the root is the only identifier common to them; the Manager maps it to
	// its own scan/job IDs.
	OnProgress func(scanID string, line ProgressLine)

	now func() time.Time
}

// Scan modes (Req 6.7, 6.11 to 6.16, 7 incremental scans).
const (
	ModeFull        = "full"
	ModeIncremental = "incremental"
	ModeDiff        = "diff"
	ModeStaged      = "staged"
)

// ScanOptions choose what one bellu-scan run covers. The zero value is a full
// scan.
type ScanOptions struct {
	// Force starts a new run even when a fresh report of the root is shared.
	Force bool
	// Mode is full (default), incremental, diff or staged. Incremental reuses
	// the file cache of the root and reports the same findings as full. Diff
	// and staged cover only the selected files.
	Mode string
	// Ref is the git ref of Mode diff.
	Ref string
	// Baseline is an absolute path of a Baseline_File; findings listed in it
	// are omitted from the report.
	Baseline string
	// Engines, when set, are the only engines the run passes to --engines: a
	// subset of the engines of the enabled Kinds. Empty runs every engine of
	// the enabled Kinds.
	Engines []string
	// Covers, when set, makes the run one stage of a project scan: Engines
	// were narrowed by the server, and only these Kinds are complete in the
	// report. Every other Kind reads as partial (Report.PartialFor).
	Covers []scanners.Kind
	// Subset says the project scan itself runs a user-chosen subset of the
	// engines, so a stage of it is partial too.
	Subset bool
}

// Partial reports whether the report of a run with these options leaves out
// findings of files or findings that exist (diff, staged, baseline, or a
// subset of the engines). A stage of a full scan is not partial: its Kinds
// are complete (see Covers). Callers must not close findings the report does
// not list.
func (o ScanOptions) Partial() bool {
	subset := len(o.Engines) > 0 && (o.Covers == nil || o.Subset)
	return o.Mode == ModeDiff || o.Mode == ModeStaged || o.Baseline != "" || subset
}

// Coordinator runs bellu-scan once per project root at a time.
type Coordinator struct {
	o   Options
	log *slog.Logger

	mu      sync.Mutex
	flights map[string]*flight

	proxyMu sync.Mutex
	proxy   *sandbox.Proxy
	proxyAL string // allow-list of proxy, joined

	verMu   sync.Mutex
	version versionInfo

	capMu    sync.Mutex
	progCaps map[string]bool // binary path -> supports `scan --progress`
}

type versionInfo struct {
	tool, rulePack string
	ok             bool
}

// flight is one run of bellu-scan for one root, shared by its callers.
type flight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	rep     *Report
	err     error
	endedAt time.Time
	opts    ScanOptions
}

// New returns a Coordinator.
func New(o Options) (*Coordinator, error) {
	if o.Binary == nil {
		return nil, errors.New("belluscan: Options.Binary is required")
	}
	if o.RunDir == "" {
		return nil, errors.New("belluscan: Options.RunDir is required")
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.OutputCap <= 0 {
		o.OutputCap = DefaultOutputCap
	}
	if o.ReuseWindow == 0 {
		o.ReuseWindow = DefaultReuseWindow
	}
	if o.now == nil {
		o.now = time.Now
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Coordinator{o: o, log: log, flights: map[string]*flight{}}, nil
}

// Close stops the egress proxy, if one was started.
func (c *Coordinator) Close() error {
	c.proxyMu.Lock()
	defer c.proxyMu.Unlock()
	if c.proxy == nil {
		return nil
	}
	err := c.proxy.Close()
	c.proxy = nil
	return err
}

// Kinds returns the enabled Kinds.
func (c *Coordinator) Kinds() []scanners.Kind { return append([]scanners.Kind(nil), c.o.Kinds...) }

// Available reports whether the binary can be found and run (Req 32.14).
func (c *Coordinator) Available() error {
	if _, err := c.o.Binary(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

var versionRe = regexp.MustCompile(`^bellu-scan (\S+) \(rule pack (\S+)\)`)

// Version returns the tool and rule pack versions from `bellu-scan --version`,
// cached after the first success. ok is false while the binary cannot run.
func (c *Coordinator) Version() (tool, rulePack string, ok bool) {
	c.verMu.Lock()
	defer c.verMu.Unlock()
	if c.version.ok {
		return c.version.tool, c.version.rulePack, true
	}
	bin, err := c.o.Binary()
	if err != nil {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = sandbox.SystemEnv(nil)
	proc.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", "", false
	}
	m := versionRe.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", "", false
	}
	c.version = versionInfo{tool: m[1], rulePack: m[2], ok: true}
	return m[1], m[2], true
}

// Scan returns the report for root. Concurrent calls for the same root share
// one child process (single-flight, Req 33.9 for the process level). A report
// finished less than ReuseWindow ago is returned again unless force is set.
// A caller whose ctx ends stops waiting; the run is cancelled when no caller
// is left.
func (c *Coordinator) Scan(ctx context.Context, root string, force bool) (*Report, error) {
	return c.ScanWith(ctx, root, ScanOptions{Force: force})
}

// ScanWith is Scan with options. A caller joins a run of the root that is in
// progress or fresh whatever its options; the report says what that run
// covered (Report.Partial), so a joined report is never read as wider than it
// is. Force starts a new run.
func (c *Coordinator) ScanWith(ctx context.Context, root string, opts ScanOptions) (*Report, error) {
	force := opts.Force
	key, err := cleanRoot(root)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	f := c.flights[key]
	if f != nil {
		select {
		case <-f.done:
			fresh := f.err == nil && c.o.ReuseWindow > 0 && c.o.now().Sub(f.endedAt) < c.o.ReuseWindow
			if force || !fresh {
				f = nil
			}
		default:
		}
	}
	if f == nil {
		fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &flight{done: make(chan struct{}), cancel: cancel, opts: opts}
		c.flights[key] = f
		go c.lead(fctx, key, f)
	}
	f.waiters++
	c.mu.Unlock()

	select {
	case <-f.done:
		c.release(f, false)
		return f.rep, f.err
	case <-ctx.Done():
		c.release(f, true)
		return nil, ctx.Err()
	}
}

func (c *Coordinator) release(f *flight, abandon bool) {
	c.mu.Lock()
	f.waiters--
	last := f.waiters == 0
	c.mu.Unlock()
	if abandon && last {
		f.cancel()
	}
}

func (c *Coordinator) lead(ctx context.Context, key string, f *flight) {
	defer f.cancel()
	rep, err := c.run(ctx, key, f.opts)
	c.mu.Lock()
	f.rep, f.err, f.endedAt = rep, err, c.o.now()
	close(f.done)
	// A failed or cancelled flight is not reused: drop it when it is ours.
	if c.flights[key] == f {
		switch {
		case err != nil || c.o.ReuseWindow < 0:
			delete(c.flights, key)
		default:
			// Drop the report once the reuse window has passed, so a big
			// report is not kept per root forever.
			time.AfterFunc(c.o.ReuseWindow, func() {
				c.mu.Lock()
				if c.flights[key] == f {
					delete(c.flights, key)
				}
				c.mu.Unlock()
			})
		}
	}
	c.mu.Unlock()
}

func cleanRoot(root string) (string, error) {
	if root == "" {
		return "", errors.New("belluscan: empty root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func (c *Coordinator) isolate() bool {
	if c.o.IsolateNet != nil {
		return *c.o.IsolateNet
	}
	return sandbox.EgressEnforced()
}

func (c *Coordinator) ensureProxy(bskgURL string, osvFallback bool) (string, error) {
	c.proxyMu.Lock()
	defer c.proxyMu.Unlock()
	hosts := sandbox.AllowList(bskgURL, osvFallback)
	al := strings.Join(hosts, ",")
	if c.proxy != nil {
		if al != c.proxyAL {
			c.proxy.SetAllow(hosts)
			c.proxyAL = al
		}
		return c.proxy.Path, nil
	}
	p, err := sandbox.StartProxy(c.o.RunDir, hosts, c.log)
	if err != nil {
		return "", err
	}
	c.proxy, c.proxyAL = p, al
	return p.Path, nil
}

// gitWorkTree reports whether root holds a .git directory or file (a
// worktree or submodule) and git is on PATH.
func gitWorkTree(root string) bool {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return false
	}
	_, err := exec.LookPath("git")
	return err == nil
}

// run executes bellu-scan for key and parses the report.
func (c *Coordinator) run(ctx context.Context, root string, opts ScanOptions) (*Report, error) {
	bin, err := c.o.Binary()
	if err != nil {
		return nil, &RunError{Reason: ReasonUnavailable, Msg: err.Error(), Err: ErrUnavailable}
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "target is not a directory", Err: scanners.ErrTargetUnreachable}
	}
	engines := EnginesForKinds(c.o.Kinds)
	if len(engines) == 0 {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "no scanner kind is enabled"}
	}
	if len(opts.Engines) > 0 {
		chosen, err := selectEngines(engines, opts.Engines)
		if err != nil {
			return nil, &RunError{Reason: ReasonScannerError, Msg: err.Error()}
		}
		engines = chosen
	}
	plan := c.planFor(ctx)
	vp := resolveVulnParams(c.o, plan)
	engines = vp.engines(engines)
	useVuln, useSecrets := false, false
	for _, e := range engines {
		useVuln = useVuln || e == EngineVuln
		useSecrets = useSecrets || e == EngineSecrets
	}
	if err := os.MkdirAll(c.o.RunDir, 0o700); err != nil {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "run dir: " + err.Error()}
	}
	home, err := os.MkdirTemp(c.o.RunDir, "scan-")
	if err != nil {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "scratch dir: " + err.Error()}
	}
	defer os.RemoveAll(home)

	key := ""
	if vp.Key != nil {
		key = vp.Key()
	}
	p := sandbox.Params{
		Binary: bin, Target: root, Engines: engines, HomeDir: home,
		BSKGURL: vp.BSKGURL, BSKGKey: key, Offline: c.o.Offline, NoOSVFall: vp.NoOSVFallback,
	}
	if opts.Mode != "" && opts.Mode != ModeFull && opts.Mode != ModeIncremental && opts.Mode != ModeDiff && opts.Mode != ModeStaged {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "unknown scan mode"}
	}
	cacheHome, err := c.cacheHome(root, vp.CacheKey)
	if err != nil {
		return nil, &RunError{Reason: ReasonScannerError, Msg: "cache dir: " + err.Error()}
	}
	p.CacheHome = cacheHome
	p.Incremental = opts.Mode == ModeIncremental
	p.Staged = opts.Mode == ModeStaged
	if opts.Mode == ModeDiff {
		p.Diff = opts.Ref
	}
	p.Baseline = opts.Baseline
	progressMode := progressNone
	if c.o.OnProgress != nil {
		progressMode = c.progressMode(bin)
	}
	p.Progress = progressMode == progressFD
	if progressMode == progressFile {
		p.ProgressFile = filepath.Join(home, "progress.ndjson")
		_ = os.Remove(p.ProgressFile) // a file left by an earlier run
	}
	p.GitHistory = c.o.GitHistory && useSecrets && (opts.Mode == "" || opts.Mode == ModeFull || opts.Mode == ModeIncremental) && gitWorkTree(root)
	var warns []string
	// bellu-scan reaches the egress proxy over a Unix socket, which it does
	// not support on Windows. Windows has no per-process network filter
	// either, so there the child connects directly (egress is not enforced).
	if useVuln && !c.o.Offline && runtime.GOOS == "windows" {
		warns = append(warns, "egress_not_enforced: Windows has no per-process network filter")
	} else if useVuln && !c.o.Offline {
		sock, err := c.ensureProxy(vp.BSKGURL, !vp.NoOSVFallback)
		if err != nil {
			return nil, &RunError{Reason: ReasonScannerError, Msg: "egress proxy: " + err.Error()}
		}
		p.ProxySock = sock
		if mode, why := sandbox.HostEgress(); mode == sandbox.EgressNone {
			warns = append(warns, "egress_not_enforced: "+why)
		}
	}
	isolate := c.isolate()
	cmd, envWarns, err := sandbox.Command(p, isolate)
	if err != nil {
		return nil, &RunError{Reason: ReasonScannerError, Msg: sandbox.Scrub(err.Error(), key)}
	}
	warns = append(warns, envWarns...)

	rctx, cancel := context.WithTimeout(ctx, c.o.Timeout)
	defer cancel()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &RunError{Reason: ReasonScannerError, Msg: err.Error()}
	}
	var stderr limitedBuffer
	stderr.limit = stderrLimit
	cmd.Stderr = &stderr
	var progressR *os.File
	if p.Progress {
		var progressW *os.File
		progressR, progressW, err = os.Pipe()
		if err != nil {
			return nil, &RunError{Reason: ReasonScannerError, Msg: "progress pipe: " + err.Error()}
		}
		cmd.ExtraFiles = []*os.File{progressW} // fd 3 in the child
		// The parent's write end must close after Start (or a failed Start)
		// so the reader sees EOF once the child and its group are gone.
		defer progressW.Close()
		defer progressR.Close()
	}
	proc.Hide(cmd)
	if err := cmd.Start(); err != nil {
		reason := ReasonScannerError
		if isolate {
			reason = ReasonNetIsolation
		}
		return nil, &RunError{Reason: reason, Msg: "start: " + sandbox.Scrub(err.Error(), key), Err: err}
	}

	if aerr := sandbox.Attach(cmd); aerr != nil {
		warns = append(warns, "sandbox_job_not_applied: "+aerr.Error())
	}

	var progDone chan struct{}
	exited := make(chan struct{}) // closed once the child has exited
	if p.ProgressFile != "" {
		tail := newTailReader(p.ProgressFile, exited)
		progDone = make(chan struct{})
		go func() {
			defer close(progDone)
			defer tail.Close()
			c.readProgress(tail, root)
		}()
	} else if progressR != nil {
		_ = cmd.ExtraFiles[0].Close()
		progDone = make(chan struct{})
		go func() {
			defer close(progDone)
			c.readProgress(progressR, root)
		}()
	}
	var capped bool
	var out bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		n, _ := io.Copy(&out, io.LimitReader(stdout, c.o.OutputCap+1))
		if n > c.o.OutputCap {
			capped = true
			sandbox.KillGroup(cmd)
		}
		_, _ = io.Copy(io.Discard, stdout) // let the killed child finish
	}()
	waitDone := make(chan error, 1)
	go func() {
		<-readDone // all stdout read before Wait closes the pipe
		waitDone <- cmd.Wait()
	}()
	var werr error
	timedOut := false
	select {
	case werr = <-waitDone:
	case <-rctx.Done():
		timedOut = ctx.Err() == nil
		sandbox.KillGroup(cmd)
		werr = <-waitDone
	}
	sandbox.KillGroup(cmd) // children that outlived the leader
	close(exited)
	if p.ProgressFile != "" {
		select {
		case <-progDone:
		case <-time.After(2 * time.Second):
		}
	} else if progDone != nil {
		// EOF arrives once every holder of fd 3 is gone. A process that left
		// the group could still hold it; closing the read end after a grace
		// period then unblocks the reader so nothing leaks.
		select {
		case <-progDone:
		case <-time.After(2 * time.Second):
			_ = progressR.Close()
			<-progDone
		}
	}
	switch {
	case capped:
		return nil, &RunError{Reason: ReasonOutputCap, Msg: fmt.Sprintf("output exceeded %d bytes", c.o.OutputCap)}
	case timedOut:
		return nil, &RunError{Reason: ReasonTimeout, Msg: fmt.Sprintf("scan exceeded %s", c.o.Timeout), Err: context.DeadlineExceeded}
	case ctx.Err() != nil:
		return nil, ctx.Err()
	}
	if werr != nil {
		var ee *exec.ExitError
		code := -1
		if errors.As(werr, &ee) {
			code = ee.ExitCode()
		}
		// Exit 1 means findings at or above --fail-on, which bellud never
		// passes; it is still a completed scan (Req 32.11).
		if code != 1 {
			return nil, &RunError{Reason: ReasonScannerError, Msg: fmt.Sprintf("exit status %d: %s", code, c.excerpt(stderr.String(), key, root))}
		}
	}
	rep, perr := ParseReport(&out)
	if perr != nil {
		reason := ReasonUnparseable
		if errors.Is(perr, ErrUnsupportedSchema) {
			reason = ReasonUnsupportedSchema
		}
		return nil, &RunError{Reason: reason, Msg: c.excerpt(perr.Error(), key, root), Err: perr}
	}
	for _, w := range warns {
		rep.Warn(w)
	}
	rep.mode, rep.partial = opts.Mode, opts.Partial()
	if opts.Covers != nil {
		rep.covers = map[scanners.Kind]bool{}
		for _, k := range opts.Covers {
			rep.covers[k] = true
		}
	}
	rep.vuln = c.vulnRunFor(plan, vp)
	if rep.mode == "" {
		rep.mode = ModeFull
	}
	return rep, nil
}

// readProgress decodes the NDJSON progress stream until EOF. A line that does
// not parse is dropped with a warning and the scan goes on (Req 6.3). If no
// percent 100 line arrives the report and exit code decide the outcome and the
// last percent stays as it was (Req 6.4), so nothing is synthesized here.
func (c *Coordinator) readProgress(r io.Reader, scanID string) {
	br := bufio.NewReaderSize(r, 64<<10)
	const maxLine = 1 << 20
	var buf []byte
	discard := false // inside an over-long line
	for {
		chunk, isPrefix, err := br.ReadLine()
		if err != nil {
			_, _ = io.Copy(io.Discard, r)
			return
		}
		if discard {
			discard = isPrefix
			continue
		}
		buf = append(buf, chunk...)
		if len(buf) > maxLine {
			buf, discard = buf[:0], isPrefix
			c.log.Warn("progress line discarded", "scan_id", scanID, "reason", "line too long")
			continue
		}
		if isPrefix {
			continue
		}
		line := bytes.TrimSpace(buf)
		if len(line) > 0 {
			if pl, ok := ParseProgressLine(line); ok {
				c.o.OnProgress(scanID, pl)
			} else {
				c.log.Warn("progress line discarded", "scan_id", scanID)
			}
		}
		buf = buf[:0]
	}
}

// How progress reaches the coordinator.
const (
	progressNone = iota
	progressFD   // --progress: fd 3 through cmd.ExtraFiles (Linux, macOS)
	progressFile // --progress-file: a file the coordinator tails (Windows)
)

// progressMode reports how bin can report progress, from `bin scan --help`.
// Windows cannot pass fd 3 to a child, so there it needs --progress-file. The
// answer is cached per binary path once the probe ran successfully.
func (c *Coordinator) progressMode(bin string) int {
	flag := []byte("--progress")
	mode := progressFD
	if runtime.GOOS == "windows" {
		flag, mode = []byte("--progress-file"), progressFile
	}
	c.capMu.Lock()
	defer c.capMu.Unlock()
	if v, ok := c.progCaps[bin]; ok {
		if v {
			return mode
		}
		return progressNone
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "scan", "--help")
	cmd.Env = sandbox.SystemEnv(nil)
	proc.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return progressNone // not cached: the binary may be fixed later
	}
	v := bytes.Contains(out, flag)
	if c.progCaps == nil {
		c.progCaps = map[string]bool{}
	}
	c.progCaps[bin] = v
	if v {
		return mode
	}
	return progressNone
}

// cacheHome is the persistent HOME of bellu-scan runs for root, holding its
// file cache. It is created on first use.
func (c *Coordinator) cacheHome(root, cacheKey string) (string, error) {
	d := c.cacheDir(root)
	if cacheKey != "" {
		d += "-" + safeCacheKey(cacheKey)
	}
	return d, os.MkdirAll(d, 0o700)
}

func (c *Coordinator) cacheDir(root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(c.o.RunDir, "cache", hex.EncodeToString(sum[:8]))
}

// safeCacheKey keeps a source cache key to letters, digits, '_' and '-'.
func safeCacheKey(k string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		}
		return '_'
	}, k)
}

// Forget deletes the file cache of root, for example after the root was
// removed. Stored findings are not touched (Req 34.8).
func (c *Coordinator) Forget(root string) error {
	key, err := cleanRoot(root)
	if err != nil {
		return err
	}
	d := c.cacheDir(key)
	// Per-source cache homes sit next to it as <dir>-<source>.
	others, _ := filepath.Glob(d + "-*")
	for _, o := range others {
		_ = os.RemoveAll(o)
	}
	return os.RemoveAll(d)
}

// excerpt scrubs the key and secrets and shortens the root path.
func (c *Coordinator) excerpt(s, key, root string) string {
	s = sandbox.Scrub(s, key)
	s = strings.ReplaceAll(s, root, ".")
	if r, err := redact.Text(strings.ToValidUTF8(s, "")); err == nil {
		s = r
	} else {
		s = redact.FailedPlaceholder
	}
	s = strings.TrimSpace(s)
	if len(s) > stderrLimit {
		s = s[:stderrLimit]
	}
	return s
}

// limitedBuffer keeps the first limit bytes written and drops the rest.
type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
