package bskgcache

import (
	"context"
	"time"

	"golang.org/x/time/rate"
)

// newLimiter returns a limiter that allows requestsPerMinute requests per
// minute with a burst of one (design: rate = requests_per_minute / 60 per second).
func newLimiter(requestsPerMinute int) *rate.Limiter {
	if requestsPerMinute < 1 {
		requestsPerMinute = DefaultRequestsPerMinute
	}
	return rate.NewLimiter(rate.Every(time.Minute/time.Duration(requestsPerMinute)), 1)
}

// backoff returns min(initial × 2^failures, max). failures is the number of
// failures so far, minus one for the first retry: after the first failure the
// wait is initial.
func backoff(initial, maxWait time.Duration, failures int) time.Duration {
	if failures < 1 {
		return 0
	}
	d := initial
	for i := 1; i < failures; i++ {
		d *= 2
		if d >= maxWait || d <= 0 {
			return maxWait
		}
	}
	return min(d, maxWait)
}

func waitLimiter(ctx context.Context, l *rate.Limiter) error { return l.Wait(ctx) }
