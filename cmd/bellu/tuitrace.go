package main

import (
	"os"
	"path/filepath"
	"sync"
)

// BELLU_TUI_TRACE=1 records what the TUI writes to the terminal
// (tui-out.bin) and, on Windows, what the console shows (tui-screen.txt),
// both in the data folder. It is a diagnosis aid for console render bugs.

// traceFile is the terminal output with every write copied to a log.
type traceFile struct {
	*os.File
	mu  sync.Mutex
	log *os.File
}

func (t *traceFile) Write(p []byte) (int, error) {
	t.mu.Lock()
	_, _ = t.log.Write(p)
	t.mu.Unlock()
	return t.File.Write(p)
}

// startTrace returns the program output options and a stop func. It does
// nothing unless BELLU_TUI_TRACE is set.
func startTrace(dataDir string) (out *traceFile, stop func()) {
	if os.Getenv("BELLU_TUI_TRACE") == "" || dataDir == "" {
		return nil, func() {}
	}
	_ = os.MkdirAll(dataDir, 0o700)
	f, err := os.Create(filepath.Join(dataDir, "tui-out.bin"))
	if err != nil {
		return nil, func() {}
	}
	stopScreen := startScreenDump(filepath.Join(dataDir, "tui-screen.txt"))
	return &traceFile{File: os.Stdout, log: f}, func() {
		stopScreen()
		_ = f.Close()
	}
}
