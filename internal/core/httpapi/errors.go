// Package httpapi holds the core HTTP API: error shape, request validation
// and registration of handlers from the contract table.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Error codes of ErrorBody.
const (
	CodeValidationFailed        = "validation_failed"
	CodeUnauthorized            = "unauthorized"
	CodeNotFound                = "not_found"
	CodeForbidden               = "forbidden"
	CodeConflict                = "conflict"
	CodeUnauthenticatedProvider = "unauthenticated_provider"
	CodeStorageFailed           = "storage_failed"
	CodeUnavailable             = "unavailable"
	CodePayloadTooLarge         = "payload_too_large"
	CodeBadGateway              = "bad_gateway"
	// CodeSessionBusyElsewhere: another live process holds the session's
	// claim, so this process takes no prompt or resume for it.
	CodeSessionBusyElsewhere = "session_busy_elsewhere"
)

// ErrUnauthorized and ErrUnavailable let handlers and middleware report the
// two statuses that no domain package owns.
var (
	ErrUnauthorized = errors.New("httpapi: unauthorized")
	ErrUnavailable  = errors.New("httpapi: unavailable")
)

// FieldError names one failing request path.
type FieldError struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ErrorDetail is the payload of ErrorBody.
type ErrorDetail struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Fields    []FieldError `json:"fields,omitempty"`
	Retryable bool         `json:"retryable"`
}

// ErrorBody is the error response of every core route.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ValidationError carries every failing path of a rejected request.
type ValidationError struct {
	Message string
	Fields  []FieldError
}

func (e *ValidationError) Error() string { return e.Message }

// codedError is an error with a fixed code and field reasons, for answers
// that are not validation failures (e.g. 404 no_usable_provider).
type codedError struct {
	code    string
	message string
	fields  []FieldError
}

func (e *codedError) Error() string { return e.message }

// notFoundReason is a not_found error whose field "model" carries reason.
func notFoundReason(reason, message string) error {
	return &codedError{code: CodeNotFound, message: message, fields: []FieldError{{Path: "model", Reason: reason}}}
}

// StatusFor is the one place that maps an error code to its HTTP status.
func StatusFor(code string) int {
	switch code {
	case CodeValidationFailed:
		return http.StatusBadRequest
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict, CodeCallbackUnreachable, CodeUnauthenticatedProvider, CodeSessionBusyElsewhere:
		return http.StatusConflict
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	case CodePayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeBadGateway, CodeIntelUnreachable:
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

// Classify is the one place that maps sentinel errors to ErrorBody. Unknown
// errors become storage_failed with a generic message, so internals do not leak.
func Classify(err error) (status int, body ErrorBody) {
	d := ErrorDetail{Message: err.Error()}
	var verr *ValidationError
	var perr *provider.Error
	var cerr *codedError
	switch {
	case errors.As(err, &cerr):
		d.Code, d.Fields = cerr.code, cerr.fields
	case errors.As(err, &verr):
		d.Code, d.Fields = CodeValidationFailed, verr.Fields
	case errors.Is(err, session.ErrNotFound), errors.Is(err, permission.ErrNotFound),
		errors.Is(err, agent.ErrUnknownAgent):
		d.Code = CodeNotFound
	case errors.Is(err, session.ErrInvalid), errors.Is(err, session.ErrInvalidTitle),
		errors.Is(err, permission.ErrBadValue), errors.Is(err, agent.ErrNoUserMessage):
		d.Code = CodeValidationFailed
	case errors.Is(err, session.ErrClaimed):
		d.Code = CodeSessionBusyElsewhere
	case errors.Is(err, agent.ErrBusy), errors.Is(err, permission.ErrConflict), errors.Is(err, session.ErrConflict), errors.Is(err, session.ErrNotPending):
		d.Code = CodeConflict
	case errors.As(err, &perr) && perr.Kind == provider.KindAuth:
		d.Code = CodeUnauthenticatedProvider
	case errors.Is(err, ErrUnauthorized):
		d.Code = CodeUnauthorized
	case errors.Is(err, ErrUnavailable):
		d.Code, d.Retryable = CodeUnavailable, true
	case errors.Is(err, session.ErrStorage):
		d.Code = CodeStorageFailed
	default:
		d.Code, d.Message = CodeStorageFailed, "internal error"
	}
	return StatusFor(d.Code), ErrorBody{Error: d}
}

// WriteError writes err as an ErrorBody with the mapped status.
func WriteError(w http.ResponseWriter, err error) {
	status, body := Classify(err)
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
