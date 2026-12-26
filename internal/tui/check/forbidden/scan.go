package forbidden

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Mode selects what Scan covers. Fast scans TUI_Scope source files only.
type Mode int

const (
	Fast Mode = iota
	Full
)

const chunkSize = 64 << 10

// Match is one occurrence. Where is "content" or "name". For content matches
// Line is 1-based and Offset is the byte offset; for names Line is 0.
type Match struct {
	Target string
	Where  string
	Line   int
	Offset int64
}

func (m Match) String() string {
	if m.Where == "name" {
		return fmt.Sprintf("%s (name)", m.Target)
	}
	return fmt.Sprintf("%s:%d", m.Target, m.Line)
}

// Unreadable is a target that could not be read.
type Unreadable struct{ Target, Reason string }

func (u Unreadable) String() string { return u.Target + ": " + u.Reason }

// Result is the outcome of a scan.
type Result struct {
	Matches    []Match
	Unreadable []Unreadable
	Files      int
	Bytes      int64
}

// ExitCode is 1 with any match, else 2 with any unreadable target, else 0.
func (r Result) ExitCode() int {
	switch {
	case len(r.Matches) > 0:
		return 1
	case len(r.Unreadable) > 0:
		return 2
	}
	return 0
}

// Options configures Scan.
type Options struct {
	Root    string   // repository root
	Mode    Mode     // Fast or Full (full-mode targets are added elsewhere)
	Scope   []string // globs; DefaultScope when nil
	Workers int      // worker pool size; defaults to min(NumCPU, 8)
}

// Hit is a content match inside a stream.
type Hit struct {
	Line   int
	Offset int64
}

// ScanReader scans r in 64 KiB chunks and returns every match.
func ScanReader(r io.Reader) ([]Hit, error) { return scanStream(r, chunkSize) }

func scanStream(r io.Reader, chunk int) ([]Hit, error) {
	re := scanPattern()
	var hits []Hit
	var carry []byte
	var base int64     // absolute offset of buf[0]
	var baseLines = 1  // line number at buf[0]
	var minStart int64 // matches starting before this were already reported
	readBuf := make([]byte, chunk)
	for eof := false; !eof; {
		n, err := io.ReadFull(r, readBuf)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			eof = true
		} else if err != nil {
			return hits, err
		}
		buf := append(carry, readBuf[:n]...)
		for _, loc := range re.FindAllIndex(buf, -1) {
			abs := base + int64(loc[0])
			if abs < minStart {
				continue
			}
			hits = append(hits, Hit{Line: baseLines + bytes.Count(buf[:loc[0]], []byte{'\n'}), Offset: abs})
			minStart = base + int64(loc[1])
		}
		if eof {
			break
		}
		keep := window
		if keep > len(buf) {
			keep = len(buf)
		}
		drop := len(buf) - keep
		baseLines += bytes.Count(buf[:drop], []byte{'\n'})
		base += int64(drop)
		carry = append([]byte(nil), buf[drop:]...)
	}
	return hits, nil
}

// Scan walks the TUI_Scope under opts.Root, matching file and directory names
// and file contents, and keeps going past unreadable targets.
func Scan(ctx context.Context, opts Options) (Result, error) {
	var res Result
	if opts.Root == "" {
		return res, errors.New("forbidden: empty root")
	}
	scope := opts.Scope
	if scope == nil {
		scope = DefaultScope
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers > 8 {
			workers = 8
		}
	}
	re := scanPattern()

	var mu sync.Mutex
	addUnreadable := func(t string, err error) {
		reason := err.Error()
		var pe *fs.PathError
		if errors.As(err, &pe) {
			reason = pe.Err.Error()
		}
		mu.Lock()
		res.Unreadable = append(res.Unreadable, Unreadable{t, reason})
		mu.Unlock()
	}
	nameCheck := func(rel string) {
		if re.MatchString(rel[strings.LastIndexByte(rel, '/')+1:]) {
			mu.Lock()
			res.Matches = append(res.Matches, Match{Target: rel, Where: "name"})
			mu.Unlock()
		}
	}

	type job struct{ abs, rel string }
	jobs := make(chan job)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				f, err := os.Open(j.abs)
				if err != nil {
					addUnreadable(j.rel, err)
					continue
				}
				cr := &countReader{r: f}
				hits, err := scanStream(cr, chunkSize)
				f.Close()
				mu.Lock()
				for _, h := range hits {
					res.Matches = append(res.Matches, Match{Target: j.rel, Where: "content", Line: h.Line, Offset: h.Offset})
				}
				res.Files++
				res.Bytes += cr.n
				mu.Unlock()
				if err != nil {
					addUnreadable(j.rel, err)
				}
			}
		}()
	}

	walkErr := filepath.WalkDir(opts.Root, func(p string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		rel, rerr := filepath.Rel(opts.Root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			addUnreadable(rel, err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if !dirMayContain(scope, rel) {
				return fs.SkipDir
			}
			// Directory names count only inside the scope proper.
			if InScope(scope, rel+"/x") {
				nameCheck(rel)
			}
			return nil
		}
		if !d.Type().IsRegular() || !InScope(scope, rel) || skipFile(rel) {
			return nil
		}
		nameCheck(rel)
		select {
		case jobs <- job{p, rel}:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	})
	close(jobs)
	wg.Wait()
	if walkErr != nil {
		return res, walkErr
	}

	sort.Slice(res.Matches, func(i, j int) bool {
		a, b := res.Matches[i], res.Matches[j]
		if a.Target != b.Target {
			return a.Target < b.Target
		}
		return a.Offset < b.Offset
	})
	sort.Slice(res.Unreadable, func(i, j int) bool { return res.Unreadable[i].Target < res.Unreadable[j].Target })
	return res, nil
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
