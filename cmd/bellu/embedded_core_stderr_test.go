//go:build !windows

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/config"
)

// captureFD2 swaps fd 2 for a pipe and returns a function that yields what
// reached the original stderr. fd 2 is restored in Cleanup.
func captureFD2(t *testing.T) func() string {
	t.Helper()
	saved, err := syscall.Dup(2)
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Dup2(int(w.Fd()), 2); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 4096)
		for {
			n, err := r.Read(b)
			mu.Lock()
			buf.Write(b[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		_ = syscall.Dup2(saved, 2)
		_ = syscall.Close(saved)
		_ = w.Close()
		<-done
		_ = r.Close()
	}
	t.Cleanup(restore)
	return func() string {
		restore()
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

// Property 1: Bug Condition. In embedded mode, bytes written to stderr by an
// early logger or by a raw write to fd 2 go to tui-core.log and never reach
// the console.
// **Validates: Requirements 1.1, 1.2, 2.1, 2.2**
func TestEmbeddedCoreStderrStaysOffConsole(t *testing.T) {
	isolate(t)
	captured := captureFD2(t)
	early := log.New(os.Stderr, "early: ", 0)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, stop, err := embeddedCore{}.Start(ctx)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	type marker struct{ via, text string }
	var markers []marker
	rapid.Check(t, func(rt *rapid.T) {
		id := rapid.StringMatching(`[a-z0-9]{12}`).Draw(rt, "id")
		m1 := "LEAK-LOGGER-" + id
		m2 := "LEAK-FD2-" + id
		early.Println(m1)
		if _, err := syscall.Write(2, []byte(m2+"\n")); err != nil {
			rt.Fatal(err)
		}
		markers = append(markers, marker{"early log.New(os.Stderr)", m1}, marker{"syscall.Write(2)", m2})
	})
	stop()

	console := captured()
	dd, err := config.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dd, "tui-core.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	logData, _ := io.ReadAll(f)

	var fails []string
	for _, m := range markers {
		if !bytes.Contains(logData, []byte(m.text)) {
			fails = append(fails, fmt.Sprintf("%s: %q missing from tui-core.log", m.via, m.text))
		}
		if strings.Contains(console, m.text) {
			fails = append(fails, fmt.Sprintf("%s: %q leaked to console stderr", m.via, m.text))
		}
	}
	if len(fails) > 0 {
		t.Fatalf("%d failures over %d markers; first failures:\n%s", len(fails), len(markers), strings.Join(fails[:min(len(fails), 6)], "\n"))
	}
}
