package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// ErrKind classifies a provider failure.
type ErrKind string

const (
	KindRateLimit      ErrKind = "rate_limit"
	KindTimeout        ErrKind = "timeout"
	KindServer         ErrKind = "server"
	KindDropped        ErrKind = "dropped"
	KindAuth           ErrKind = "auth"
	KindInvalidRequest ErrKind = "invalid_request"
	KindUnknownModel   ErrKind = "unknown_model"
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

// FromStatus classifies a non-2xx HTTP response.
func FromStatus(providerID, model string, status int, msg string) *Error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	return NewError(providerID, model, status, KindForStatus(status), msg)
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
	return NewError(providerID, model, 0, KindDropped, err.Error())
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
