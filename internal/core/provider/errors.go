package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrKind classifies a provider failure.
type ErrKind string

const (
	KindRateLimit ErrKind = "rate_limit"
	// KindQuota: the account is out of budget, credit or plan allowance.
	// Waiting does not fix it, so it is not retried.
	KindQuota          ErrKind = "quota"
	KindTimeout        ErrKind = "timeout"
	KindServer         ErrKind = "server"
	KindDropped        ErrKind = "dropped"
	KindAuth           ErrKind = "auth"
	KindInvalidRequest ErrKind = "invalid_request"
	KindUnknownModel   ErrKind = "unknown_model"
	// KindNoModel: no usable provider offers a model for the turn.
	KindNoModel ErrKind = "no_model"
	// KindModelUnavailable: the session names a model that cannot be used now.
	KindModelUnavailable ErrKind = "model_unavailable"
	// KindContextOverflow: the provider rejected the request because the
	// input does not fit the model's context window. The backoff loop does
	// not retry it; the agent loop compacts once per step instead.
	KindContextOverflow ErrKind = "context_overflow"
	// KindOutputLimit: the model hit its output limit several times in a row.
	// The agent loop raises it; adapters never do.
	KindOutputLimit ErrKind = "output_limit"
)

// Retryable reports whether failures of this kind are worth retrying.
func (k ErrKind) Retryable() bool {
	switch k {
	case KindRateLimit, KindTimeout, KindServer, KindDropped:
		return true
	}
	return false
}

// Error is the typed provider failure stored on assistant messages.
type Error struct {
	Provider  string  `json:"provider"`
	Model     string  `json:"model"`
	Status    int     `json:"status"` // 0 when there is no HTTP status
	Kind      ErrKind `json:"kind"`
	Retryable bool    `json:"retryable"`
	Message   string  `json:"message"`
	// RetryAfter is the wait the provider asked for (Retry-After), 0 when
	// it named none. It is used by the retry policy and not stored.
	RetryAfter time.Duration `json:"-"`
	// Unreachable marks a transport failure with no network path (DNS
	// lookup failure, network or host unreachable, network down). Such
	// failures are retried on their own budget.
	Unreachable bool `json:"-"`
	// ReasoningSent marks a failure of a request whose body carried
	// reasoning options mapped by the adapter. It is not stored.
	ReasoningSent bool `json:"-"`
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s/%s: %s (status %d): %s", e.Provider, e.Model, e.Kind, e.Status, e.Message)
	}
	return fmt.Sprintf("%s/%s: %s: %s", e.Provider, e.Model, e.Kind, e.Message)
}

// NewError builds an Error whose Retryable flag follows from kind.
func NewError(providerID, model string, status int, kind ErrKind, msg string) *Error {
	return &Error{Provider: providerID, Model: model, Status: status, Kind: kind, Retryable: kind.Retryable(), Message: msg}
}

// KindForStatus maps an HTTP status to an error kind. The model-not-found
// 404 is reported as unknown_model; any other unlisted 4xx is invalid_request.
func KindForStatus(status int) ErrKind {
	switch {
	case status == http.StatusTooManyRequests:
		return KindRateLimit
	case status == http.StatusRequestTimeout:
		return KindTimeout
	case status >= 500:
		return KindServer
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return KindAuth
	case status == http.StatusNotFound:
		return KindUnknownModel
	default:
		return KindInvalidRequest
	}
}

// FromStatus classifies a non-2xx HTTP response. A client error whose text
// says the input is too long for the model is a context overflow.
func FromStatus(providerID, model string, status int, msg string) *Error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	return FromBody(providerID, model, status, msg, "")
}

// FromBody is FromStatus for a response whose raw body is known. msg is the
// message shown to the user; raw is scanned too, for the error codes the
// message does not carry.
func FromBody(providerID, model string, status int, msg, raw string) *Error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	kind := KindForStatus(status)
	if Classify(status, msg+"\n"+raw) == KindQuota {
		kind = KindQuota
	}
	if kind == KindInvalidRequest && TooLong(status, msg) {
		kind = KindContextOverflow
	}
	return NewError(providerID, model, status, kind, msg)
}

// StreamError builds the error for a failure reported inside a stream (or
// by an SDK without an HTTP status). kind is the adapter's own reading of
// the failure; an invalid_request or server failure whose text says the
// input is too long becomes a context overflow.
func StreamError(providerID, model string, status int, kind ErrKind, msg string) *Error {
	if Classify(status, msg) == KindQuota {
		kind = KindQuota
	}
	if (kind == KindInvalidRequest || kind == KindServer) && TooLong(status, msg) {
		kind = KindContextOverflow
	}
	return NewError(providerID, model, status, kind, msg)
}

// FromTransport classifies a failure that carries no HTTP status. A typed
// *Error passes through. Deadline expiry is a timeout; context cancellation
// by the caller is returned unchanged so aborts are not retried. Every other
// transport failure (reset, unexpected EOF) is a dropped connection.
func FromTransport(providerID, model string, err error) error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return NewError(providerID, model, 0, KindTimeout, err.Error())
	}
	e := NewError(providerID, model, 0, KindDropped, err.Error())
	e.Unreachable = NoNetworkPath(err)
	return e
}

// NoNetworkPath reports whether err says the host cannot be reached at all:
// a failed DNS lookup, or a network or host that is unreachable or down.
func NoNetworkPath(err error) bool {
	var de *net.DNSError
	if errors.As(err, &de) {
		return true
	}
	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETDOWN)
}

// WithRetryAfter sets e.RetryAfter from the response headers h and returns
// e. It reads retry-after-ms (milliseconds), then Retry-After (seconds or
// an HTTP date). now is the time the response arrived.
func (e *Error) WithRetryAfter(h http.Header, now time.Time) *Error {
	if e != nil && h != nil {
		e.RetryAfter = RetryAfter(h, now)
	}
	return e
}

// RetryAfter returns the wait named by the headers h, 0 when there is none
// or it cannot be read.
func RetryAfter(h http.Header, now time.Time) time.Duration {
	if v := strings.TrimSpace(h.Get("retry-after-ms")); v != "" {
		if ms, err := strconv.ParseFloat(v, 64); err == nil && ms > 0 {
			return time.Duration(ms * float64(time.Millisecond))
		}
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil {
		if s <= 0 {
			return 0
		}
		return time.Duration(s * float64(time.Second))
	}
	if at, err := http.ParseTime(v); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// Dropped is the error for a stream that ended without a finish signal.
func Dropped(providerID, model string) *Error {
	return NewError(providerID, model, 0, KindDropped, "stream ended without a finish signal")
}

// IsRetryable reports whether err is a retryable provider error.
func IsRetryable(err error) bool {
	var pe *Error
	return errors.As(err, &pe) && pe.Retryable
}
