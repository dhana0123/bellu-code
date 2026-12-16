package bskgcache

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/bskg"
)

const backoffKey = "bskg-backoff-key-0123456789"

// backoffFailure is one failure input, mirroring the client failure tests
// (error mapping, timeout, unreachable/truncated, rate limited).
type backoffFailure struct {
	name string
	res  bskg.Result
	err  error
	// cause is the label the collector must record.
	cause string
}

var backoffFailures = []backoffFailure{
	{name: "unauthorized", err: &bskg.GapError{Cause: bskg.CauseUnauthorized}, cause: bskg.CauseUnauthorized},
	{name: "rate_limited", err: &bskg.GapError{Cause: bskg.CauseRateLimited}, cause: bskg.CauseRateLimited},
	{name: "timeout", err: &bskg.GapError{Cause: bskg.CauseTimeout}, cause: bskg.CauseTimeout},
	{name: "unreachable", err: &bskg.GapError{Cause: bskg.CauseUnreachable}, cause: bskg.CauseUnreachable},
	{name: "transport", err: errors.New("dial tcp: connection refused " + backoffKey), cause: bskg.CauseUnreachable},
	{name: "truncated", res: bskg.Result{Body: []byte(`{"vulnerabilities":[{"cveID":"CVE-2021-1`)}, cause: "bad_response"},
}

// backoffLooker answers from a script: a failure, or the normal answer.
type backoffLooker struct {
	calls int
	fail  *backoffFailure
	vulns string
}

func (l *backoffLooker) AffectedPackages(context.Context, string) (bskg.Result, error) {
	l.calls++
	if l.fail != nil {
		return l.fail.res, l.fail.err
	}
	return bskg.Result{Body: []byte(l.vulns)}, nil
}

func backoffWant(initial, maxWait time.Duration, n int) time.Duration {
	d := initial
	for i := 1; i < n; i++ {
		d *= 2
		if d >= maxWait {
			return maxWait
		}
	}
	return min(d, maxWait)
}

// Feature: bellu-code-clean-rebuild, Property 40: BSKG failures keep the cache and back off
//
// **Validates: Requirements 15.7**
func TestBackoffProperty_FailuresKeepCacheAndBackOff(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		initial := time.Duration(rapid.IntRange(1, 10).Draw(rt, "initialMin")) * time.Minute
		maxWait := initial * time.Duration(rapid.IntRange(1, 40).Draw(rt, "maxFactor"))
		primed := rapid.Bool().Draw(rt, "primed")
		n := rapid.IntRange(1, 9).Draw(rt, "failures")
		kinds := rapid.SliceOfN(rapid.IntRange(0, len(backoffFailures)-1), n, n).Draw(rt, "kinds")

		const vulns = `{"vulnerabilities":[{"cveID":"CVE-2021-23337","severity":"HIGH"},{"id":"GHSA-xxxx-yyyy-zzzz","severity":"low"}]}`
		looker := &backoffLooker{vulns: vulns}
		clock := time.Now()
		var logs bytes.Buffer
		e := openEngine(t)
		c := New(Options{
			Engine: e, Looker: looker, Now: func() time.Time { return clock },
			Logger: slog.New(slog.NewTextHandler(&logs, nil)),
			Config: Config{Key: backoffKey, RequestsPerMinute: 6000, BackoffInitial: initial, BackoffMax: maxWait},
		})
		purl := "pkg:npm/lodash"
		seedPackage(t, e, purl+"@4.17.20")
		ctx := context.Background()

		wantCVE, wantAdv := 0, 0
		if primed {
			c.RunOnce(ctx)
			if looker.calls != 1 {
				rt.Fatalf("priming calls = %d", looker.calls)
			}
			wantCVE, wantAdv = 1, 1
			clock = clock.Add(25 * time.Hour) // cache expired: the next sweep looks up again
		}
		if count(t, e, "cve") != wantCVE || count(t, e, "advisory") != wantAdv {
			rt.Fatalf("unexpected cache after priming")
		}

		for i, k := range kinds {
			f := backoffFailures[k]
			looker.fail = &f
			before := looker.calls
			c.RunOnce(ctx)
			if looker.calls != before+1 {
				rt.Fatalf("failure %d (%s): calls %d -> %d, want one request", i+1, f.name, before, looker.calls)
			}
			// The cache is untouched.
			if count(t, e, "cve") != wantCVE || count(t, e, "advisory") != wantAdv {
				rt.Fatalf("failure %d (%s) changed cached data", i+1, f.name)
			}
			s := c.Status()
			if primed && (s.Stale != 1 || s.Failed != 0 || s.Fresh != 0) {
				rt.Fatalf("failure %d: primed status = %+v, want stale", i+1, s)
			}
			if !primed && (s.Failed != 1 || s.Stale != 0 || s.Fresh != 0) {
				rt.Fatalf("failure %d: unprimed status = %+v, want failed", i+1, s)
			}
			if s.LastError != f.cause {
				rt.Fatalf("failure %d (%s): LastError = %q, want %q", i+1, f.name, s.LastError, f.cause)
			}

			// No request before min(initial × 2^(i), max) has passed.
			wait := backoffWant(initial, maxWait, i+1)
			if got := backoff(initial, maxWait, i+1); got != wait {
				rt.Fatalf("backoff(%d) = %s, want %s", i+1, got, wait)
			}
			clock = clock.Add(wait - time.Nanosecond)
			before = looker.calls
			c.RunOnce(ctx)
			if looker.calls != before {
				rt.Fatalf("failure %d: retried %s early", i+1, time.Nanosecond)
			}
			clock = clock.Add(time.Nanosecond)
		}

		// Recovery replaces the failure state.
		looker.fail = nil
		before := looker.calls
		c.RunOnce(ctx)
		if looker.calls != before+1 {
			rt.Fatalf("no retry after the last backoff")
		}
		if s := c.Status(); s.Fresh != 1 || s.Stale != 0 || s.Failed != 0 || s.LastError != "" {
			rt.Fatalf("status after recovery = %+v", s)
		}
		if count(t, e, "cve") != 1 || count(t, e, "advisory") != 1 {
			rt.Fatalf("cache after recovery is wrong")
		}
		if strings.Contains(logs.String(), backoffKey) {
			rt.Fatalf("key leaked into logs")
		}
	})
}

// Feature: bellu-code-clean-rebuild, Property 40 (wait formula)
//
// **Validates: Requirements 15.7**
func TestBackoffProperty_WaitIsCappedDoubling(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		initial := time.Duration(rapid.IntRange(1, 600).Draw(rt, "initialSec")) * time.Second
		maxWait := initial * time.Duration(rapid.IntRange(1, 100).Draw(rt, "factor"))
		n := rapid.IntRange(1, 200).Draw(rt, "failures")
		got := backoff(initial, maxWait, n)
		if want := backoffWant(initial, maxWait, n); got != want {
			rt.Fatalf("backoff(%s, %s, %d) = %s, want %s", initial, maxWait, n, got, want)
		}
		if got < initial || got > maxWait {
			rt.Fatalf("backoff %s outside [%s, %s]", got, initial, maxWait)
		}
		if next := backoff(initial, maxWait, n+1); next < got {
			rt.Fatalf("backoff decreased: %s then %s", got, next)
		}
	})
}
