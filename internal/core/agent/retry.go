package agent

import (
	"context"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Backoff bounds for provider retries (Requirement 7.4).
const (
	RetryInitialDelay = time.Second
	RetryMaxDelay     = 30 * time.Second
	// MaxRetriesLimit is the largest value runtime.max_retries accepts.
	MaxRetriesLimit = 10
)

// Clock waits for retry delays. Tests inject a fake.
type Clock interface {
	// Sleep blocks for d or until ctx is done, and returns ctx.Err() in the
	// second case.
	Sleep(ctx context.Context, d time.Duration) error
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

// RetryDelay returns the wait before retry number k (0-based):
// min(1s × 2^k, 30s).
func RetryDelay(k int) time.Duration {
	if k < 0 {
		k = 0
	}
	d := RetryInitialDelay
	for i := 0; i < k; i++ {
		d *= 2
		if d >= RetryMaxDelay {
			return RetryMaxDelay
		}
	}
	if d > RetryMaxDelay {
		return RetryMaxDelay
	}
	return d
}

// resolveMaxRetries applies the default (3) and clamps to 0..10.
func resolveMaxRetries(n *int) int {
	if n == nil {
		return config.DefaultMaxRetries
	}
	return min(max(*n, 0), MaxRetriesLimit)
}

// retryable reports whether err is a retryable provider error.
func retryable(err error) bool {
	var pe *provider.Error
	return errors.As(err, &pe) && pe.Retryable
}
