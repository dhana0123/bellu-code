package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/config"
)

// stopWait bounds how long stop waits for the server to drain.
const stopWait = 8 * time.Second

// embeddedCore implements Launcher with the serve machinery: it runs the whole
// server of `bellu serve` in this process on 127.0.0.1 with a free port, and
// stops it when the returned stop function is called.
type embeddedCore struct{}

// startLine receives the stdout of serve and reports the listen address from
// its "Bellu Code: <url>" line.
type startLine struct {
	mu   sync.Mutex
	buf  strings.Builder
	addr chan string
	done bool
}

func (w *startLine) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return len(p), nil
	}
	w.buf.Write(p)
	text := w.buf.String()
	i := strings.IndexByte(text, '\n')
	if i < 0 {
		return len(p), nil
	}
	w.done = true
	line := strings.TrimSpace(text[:i])
	if u, err := url.Parse(strings.TrimSpace(strings.TrimPrefix(line, "Bellu Code:"))); err == nil && u.Host != "" {
		w.addr <- u.Host
	} else {
		w.addr <- ""
	}
	return len(p), nil
}

// Start implements Launcher. The server logs go to a file in the data folder
// for as long as it runs, so they never draw over the terminal.
func (embeddedCore) Start(ctx context.Context) (string, func(), error) {
	restoreStderr := func() {}
	if dd, err := config.DataDir(); err == nil {
		if err := os.MkdirAll(dd, 0o700); err == nil {
			if f, err := os.OpenFile(filepath.Join(dd, "tui-core.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				restoreFd := redirectStderr(f)
				prevLog := log.Writer()
				prevSlog := slog.Default()
				log.SetOutput(f)
				slog.SetDefault(slog.New(slog.NewTextHandler(f, nil)))
				restoreStderr = func() {
					slog.SetDefault(prevSlog)
					log.SetOutput(prevLog)
					restoreFd()
					_ = f.Close()
				}
			}
		}
	}
	run, cancel := context.WithCancel(context.Background())
	out := &startLine{addr: make(chan string, 1)}
	exited := make(chan error, 1)
	go func() {
		exited <- serveContext(run, false, []string{"--hostname", "127.0.0.1", "--port", "0"}, out)
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case <-exited:
			case <-time.After(stopWait):
			}
			restoreStderr()
		})
	}
	select {
	case addr := <-out.addr:
		if addr == "" {
			stop()
			return "", nil, errors.New("embedded server printed no address")
		}
		return addr, stop, nil
	case err := <-exited:
		restoreStderr()
		cancel()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return "", nil, fmt.Errorf("embedded server: %w", err)
	case <-ctx.Done():
		stop()
		return "", nil, ctx.Err()
	}
}
