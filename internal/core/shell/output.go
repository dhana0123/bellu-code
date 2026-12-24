package shell

import (
	"os"
	"sync"
	"unicode/utf8"
)

// outFile is the output file of one shell. It keeps the tail once the file
// passes DisplayLimit; offsets seen by callers are logical stream offsets.
type outFile struct {
	mu     sync.Mutex
	f      *os.File
	base   int64 // logical offset of the first byte in the file
	length int64 // bytes in the file
	closed bool
}

// Write appends p, trimming the file to its tail when it grows too large.
func (o *outFile) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return len(p), nil
	}
	n, err := o.f.WriteAt(p, o.length)
	o.length += int64(n)
	if err != nil {
		return n, err
	}
	if o.length > DisplayLimit {
		o.trimLocked()
	}
	return len(p), nil
}

// trimLocked keeps the last DisplayLimit/2 bytes.
func (o *outFile) trimLocked() {
	keep := int64(DisplayLimit / 2)
	buf := make([]byte, keep)
	n, err := o.f.ReadAt(buf, o.length-keep)
	if err != nil && n != len(buf) {
		return
	}
	if err := o.f.Truncate(0); err != nil {
		return
	}
	if _, err := o.f.WriteAt(buf, 0); err != nil {
		return
	}
	o.base += o.length - keep
	o.length = keep
}

func (o *outFile) flush() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.closed {
		_ = o.f.Sync()
	}
}

// size returns the logical stream length.
func (o *outFile) size() int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.base + o.length
}

// close closes the file and optionally removes it.
func (o *outFile) close(remove bool, path string) {
	o.mu.Lock()
	if !o.closed {
		o.closed = true
		_ = o.f.Close()
	}
	o.mu.Unlock()
	if remove {
		_ = os.Remove(path)
	}
}

// tail returns the last n bytes as a string cut at a rune boundary.
func (o *outFile) tail(n int) string {
	out := o.read(nil, n)
	return out.Output
}

// read implements the cursor rules of Registry.Output.
func (o *outFile) read(cursor *int64, limit int) Output {
	o.mu.Lock()
	defer o.mu.Unlock()
	size := o.base + o.length
	var start int64
	truncated := false
	switch {
	case cursor == nil:
		start = o.base
		if size > int64(limit) {
			start = size - int64(limit)
			truncated = true
		}
		if start < o.base {
			start = o.base
		}
		if o.base > 0 {
			truncated = true
		}
	case *cursor < o.base:
		start = o.base
		truncated = true
	case *cursor > size:
		start = size
	default:
		start = *cursor
	}
	end := start + int64(limit)
	if end > size {
		end = size
	}
	if o.closed || end <= start {
		return Output{Cursor: start, Size: size, Truncated: truncated}
	}
	buf := make([]byte, end-start)
	n, _ := o.f.ReadAt(buf, start-o.base)
	buf = buf[:n]
	// A start inside a rune moves forward to the next boundary.
	skip := 0
	for skip < len(buf) && skip < utf8.UTFMax && !utf8.RuneStart(buf[skip]) {
		skip++
	}
	buf = buf[skip:]
	start += int64(skip)
	// An end inside a rune moves back, unless more bytes follow at EOF of
	// the stream (an incomplete rune at the very end stays out until
	// completed).
	buf = buf[:validPrefix(buf)]
	// A limit below the width of the next rune would give an empty page
	// that never advances the cursor; return that whole rune instead.
	if len(buf) == 0 && start < size {
		extra := make([]byte, min(int64(utf8.UTFMax), size-start))
		m, _ := o.f.ReadAt(extra, start-o.base)
		extra = extra[:m]
		if _, w := utf8.DecodeRune(extra); w > 0 && (utf8.FullRune(extra) || len(extra) == utf8.UTFMax) {
			buf = extra[:w]
		}
	}
	return Output{Output: string(buf), Cursor: start + int64(len(buf)), Size: size, Truncated: truncated}
}

// validPrefix returns the length of b up to the last complete rune; invalid
// bytes in the middle are kept.
func validPrefix(b []byte) int {
	for i := 1; i <= utf8.UTFMax-1 && i <= len(b); i++ {
		c := b[len(b)-i]
		if utf8.RuneStart(c) {
			if c >= 0xC0 && !utf8.FullRune(b[len(b)-i:]) {
				return len(b) - i
			}
			return len(b)
		}
	}
	return len(b)
}
