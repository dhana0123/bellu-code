package agent

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Retry policy of one step (Requirement 15.5).
const (
	// DefaultMaxRetries is the default of runtime.max_retries.
	DefaultMaxRetries = config.DefaultMaxRetries
	// MaxRetriesLimit is the largest value runtime.max_retries accepts.
	MaxRetriesLimit = 10

	RetryInitialDelay = 2 * time.Second
	RetryMaxDelay     = 10 * time.Second // per gap, before jitter
	RetryJitterMin    = 0.8
	RetryJitterMax    = 1.2
	// RetryAfterMax caps the wait a provider may ask for.
	RetryAfterMax = 15 * time.Minute
	// UnreachableWindow is how long failures with no network path are
	// retried, counted from the first such failure of the step.
	UnreachableWindow = time.Hour
	// UnreachableMaxDelay caps each gap of the no-network-path schedule.
	UnreachableMaxDelay = 30 * time.Second
	// MaxTimeoutRetries is the number of retries of timed-out attempts.
	MaxTimeoutRetries = 3
)

// Clock waits for retry delays. Tests inject a fake.
type Clock interface {
	// Sleep blocks for d or until ctx is done, and returns ctx.Err() in the
	// second case.
	Sleep(ctx context.Context, d time.Duration) error
}

// NowClock is a Clock that also tells the time. The retry policy uses Now
// for the no-network-path window and the scheduled time of a retry; a Clock
// without it falls back to time.Now.
type NowClock interface {
	Clock
	Now() time.Time
}

type realClock struct{}

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (realClock) Now() time.Time { return time.Now() }

// clockNow returns the time of c, or the real time when c cannot tell it.
func clockNow(c Clock) time.Time {
	if nc, ok := c.(NowClock); ok {
		return nc.Now()
	}
	return time.Now()
}

// RetryDelay returns the wait before retry k (0-based) without jitter:
// min(2s × 2^k, 10s).
func RetryDelay(k int) time.Duration { return backoff(k, RetryMaxDelay) }

// UnreachableDelay is RetryDelay for failures with no network path, with
// gaps up to 30s.
func UnreachableDelay(k int) time.Duration { return backoff(k, UnreachableMaxDelay) }

func backoff(k int, ceiling time.Duration) time.Duration {
	d := RetryInitialDelay
	for i := 0; i < k && d < ceiling; i++ {
		d *= 2
	}
	return min(d, ceiling)
}

// jitter scales d by the factor 0.8 + 0.4·u, where u in [0, 1) comes from
// the random source.
func jitter(d time.Duration, u float64) time.Duration {
	u = min(max(u, 0), 1)
	return time.Duration(float64(d) * (RetryJitterMin + (RetryJitterMax-RetryJitterMin)*u))
}

// resolveMaxRetries applies the default (10) and clamps to 0..10.
func resolveMaxRetries(n *int) int {
	if n == nil {
		return DefaultMaxRetries
	}
	return min(max(*n, 0), MaxRetriesLimit)
}

// retryable reports whether err is a retryable provider error.
func retryable(err error) bool {
	var pe *provider.Error
	return errors.As(err, &pe) && pe.Retryable
}

// RetryPolicy decides the retries of one step. A new step uses a new
// policy. It is not safe for concurrent use.
type RetryPolicy struct {
	max   int
	clock Clock
	rand  func() float64

	general  int // retries counted against max
	timeouts int
	// no-network-path schedule
	unreachable      int
	unreachableSince time.Time
}

// NewRetryPolicy returns the policy of one step. maxRetries is runtime.max_retries
// (0 turns every retry off). random returns values in [0, 1); nil uses
// math/rand/v2.
func NewRetryPolicy(maxRetries int, clock Clock, random func() float64) *RetryPolicy {
	if clock == nil {
		clock = realClock{}
	}
	if random == nil {
		random = rand.Float64
	}
	return &RetryPolicy{max: min(max(maxRetries, 0), MaxRetriesLimit), clock: clock, rand: random}
}

// Attempts is the number of retries granted so far.
func (p *RetryPolicy) Attempts() int { return p.general + p.unreachable }

// Next reports whether err is retried and the wait before the retry.
//
//   - Errors that are not retryable provider errors are not retried.
//   - Failures with no network path use their own schedule (gaps up to
//     30s) for up to one hour from the first one, and do not spend the
//     general count.
//   - Every other retryable failure spends one of max retries; timeouts
//     are retried at most 3 times.
//   - The wait is the backoff times a jitter factor in [0.8, 1.2], raised
//     to the provider's Retry-After when longer (capped at 15 minutes).
func (p *RetryPolicy) Next(err error) (time.Duration, bool) {
	var pe *provider.Error
	if p.max == 0 || !errors.As(err, &pe) || !pe.Retryable {
		return 0, false
	}
	var d time.Duration
	if pe.Unreachable {
		now := clockNow(p.clock)
		if p.unreachable == 0 {
			p.unreachableSince = now
		}
		d = min(jitter(UnreachableDelay(p.unreachable), p.rand()), UnreachableMaxDelay)
		if now.Add(d).Sub(p.unreachableSince) > UnreachableWindow {
			return 0, false
		}
		p.unreachable++
	} else {
		if p.general >= p.max {
			return 0, false
		}
		if pe.Kind == provider.KindTimeout {
			if p.timeouts >= MaxTimeoutRetries {
				return 0, false
			}
			p.timeouts++
		}
		d = jitter(RetryDelay(p.general), p.rand())
		p.general++
	}
	if ra := min(pe.RetryAfter, RetryAfterMax); ra > d {
		d = ra
	}
	return d, true
}
