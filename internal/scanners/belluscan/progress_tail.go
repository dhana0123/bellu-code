package belluscan

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// tailPoll is how often a progress file is checked for new lines.
const tailPoll = 150 * time.Millisecond

// tailReader reads a file that another process is still writing. At the end
// of the file it waits for more data instead of returning io.EOF, until done
// is closed; then it returns what is left and io.EOF. The file may not exist
// yet when reading starts. It carries progress on Windows, where a child
// cannot be handed file descriptor 3 (bellu-scan --progress-file).
type tailReader struct {
	path string
	done <-chan struct{}
	f    *os.File
}

func newTailReader(path string, done <-chan struct{}) *tailReader {
	return &tailReader{path: path, done: done}
}

func (t *tailReader) Read(p []byte) (int, error) {
	for {
		if t.f == nil {
			f, err := os.Open(t.path)
			switch {
			case err == nil:
				t.f = f
			case errors.Is(err, fs.ErrNotExist):
				if t.finished() {
					return 0, io.EOF
				}
				continue
			default:
				return 0, err
			}
		}
		n, err := t.f.Read(p)
		if n > 0 {
			return n, nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		// At the end of what is written so far. Once the writer is gone, a
		// last read picks up anything written before it exited.
		select {
		case <-t.done:
			n, err := t.f.Read(p)
			if n > 0 {
				return n, nil
			}
			if err == nil {
				err = io.EOF
			}
			return 0, err
		default:
		}
		if t.finished() {
			continue
		}
	}
}

// finished waits one poll interval and reports whether done was closed.
func (t *tailReader) finished() bool {
	select {
	case <-t.done:
		return true
	case <-time.After(tailPoll):
		return false
	}
}

// Close closes the file if it was opened.
func (t *tailReader) Close() error {
	if t.f == nil {
		return nil
	}
	return t.f.Close()
}
