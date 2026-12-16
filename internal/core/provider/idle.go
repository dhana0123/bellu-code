package provider

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// DefaultStreamIdleTimeout is the default for runtime.stream_idle_timeout_s.
const DefaultStreamIdleTimeout = 120 * time.Second

// idleReader wraps a response body. When no bytes arrive for the idle
// timeout it closes the body and fails reads with Kind=timeout.
type idleReader struct {
	rc       io.ReadCloser
	timeout  time.Duration
	provider string
	model    string

	mu       sync.Mutex
	timer    *time.Timer
	timedOut bool
	stopped  bool
}

// NewIdleReader wraps rc. A non-positive timeout uses DefaultStreamIdleTimeout.
func NewIdleReader(rc io.ReadCloser, timeout time.Duration, providerID, model string) io.ReadCloser {
	if timeout <= 0 {
		timeout = DefaultStreamIdleTimeout
	}
	r := &idleReader{rc: rc, timeout: timeout, provider: providerID, model: model}
	r.timer = time.AfterFunc(timeout, r.expire)
	return r
}

func (r *idleReader) expire() {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.timedOut = true
	r.mu.Unlock()
	_ = r.rc.Close() // unblocks a pending Read
}

func (r *idleReader) timeoutErr() *Error {
	return NewError(r.provider, r.model, 0, KindTimeout,
		fmt.Sprintf("no data received for %s", r.timeout))
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, err := r.rc.Read(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timedOut {
		return n, r.timeoutErr()
	}
	if n > 0 && !r.stopped {
		r.timer.Reset(r.timeout)
	}
	return n, err
}

func (r *idleReader) Close() error {
	r.mu.Lock()
	r.stopped = true
	r.timer.Stop()
	r.mu.Unlock()
	return r.rc.Close()
}
