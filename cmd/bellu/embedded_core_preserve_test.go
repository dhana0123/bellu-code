//go:build !windows

package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Property 2: Preservation. After an embedded core is stopped, os.Stderr, the
// log default, the slog default and raw fd 2 all write to the original stderr
// again, and Start reports the server address.
// **Validates: Requirements 3.3, 3.4, 3.5**
func TestEmbeddedCorePreservesStderrAfterStop(t *testing.T) {
	isolate(t)
	captured := captureFD2(t)
	var markers []string
	rapid.Check(t, func(rt *rapid.T) {
		runs := rapid.IntRange(1, 2).Draw(rt, "runs")
		for i := 0; i < runs; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			addr, stop, err := embeddedCore{}.Start(ctx)
			if err != nil {
				cancel()
				rt.Fatalf("start: %v", err)
			}
			if addr == "" {
				stop()
				cancel()
				rt.Fatal("Start returned empty addr")
			}
			stop()
			cancel()
		}
		id := rapid.StringMatching(`[a-z0-9]{12}`).Draw(rt, "id")
		ms := []string{"KEEP-OSSTDERR-" + id, "KEEP-LOG-" + id, "KEEP-SLOG-" + id, "KEEP-FD2-" + id}
		fmt.Fprintln(os.Stderr, ms[0])
		log.Print(ms[1])
		slog.Info(ms[2])
		if _, err := syscall.Write(2, []byte(ms[3]+"\n")); err != nil {
			rt.Fatal(err)
		}
		markers = append(markers, ms...)
	})
	console := captured()
	var missing []string
	for _, m := range markers {
		if !strings.Contains(console, m) {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("%d of %d markers missing from original stderr: %v", len(missing), len(markers), missing[:min(len(missing), 6)])
	}
}
