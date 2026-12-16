package belluscan

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

// Feature: project-scan-dashboard, Property 17: Missing terminal progress falls back to exit code
// **Validates: Requirements 6.4**
func TestPropertyProgressExitFallback(t *testing.T) {
	// Every iteration spawns a shell-script scanner, so keep the count modest.
	if f := flag.Lookup("rapid.checks"); f != nil && f.Value.String() == "100" {
		_ = flag.Set("rapid.checks", "30")
	}
	rapid.Check(t, func(rt *rapid.T) {
		deltas := rapid.SliceOfN(rapid.IntRange(0, 20), 0, 6).Draw(rt, "deltas")
		code := rapid.SampledFrom([]int{0, 1, 2, 3, 70}).Draw(rt, "exit")

		var sb strings.Builder
		pct, want := 0, -1
		for _, d := range deltas {
			pct += d
			if pct > 99 {
				pct = 99
			}
			want = pct
			fmt.Fprintf(&sb, "echo '{\"schema_version\":1,\"type\":\"progress\",\"ts\":\"t\",\"percent\":%d}' >&3\n", pct)
		}
		if code <= 1 {
			sb.WriteString(catFull())
		}
		fmt.Fprintf(&sb, "exit %d\n", code)

		bin, _ := progressFake(t, true, sb.String())
		var mu sync.Mutex
		last := -1
		c := newCo(t, bin, func(o *Options) {
			o.OnProgress = func(_ string, l ProgressLine) {
				if l.Percent != nil {
					mu.Lock()
					last = *l.Percent
					mu.Unlock()
				}
			}
		})
		_, err := c.Scan(context.Background(), t.TempDir(), false)

		if code <= 1 {
			if err != nil {
				rt.Fatalf("exit %d: unexpected error %v", code, err)
			}
		} else {
			var re *RunError
			if !errors.As(err, &re) || re.Reason != ReasonScannerError {
				rt.Fatalf("exit %d: want scanner_error, got %v", code, err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if last != want {
			rt.Fatalf("last percent %d, want %d (exit %d, no synthesized 100)", last, want, code)
		}
	})
}
