// Package contract declares the HTTP operations of the core API. The Op table
// is the single source of truth: handlers are registered from it and the
// OpenAPI generator reads it, so a route cannot exist without a declaration.
package contract

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// StreamSpec marks an operation as a server-sent event stream.
type StreamSpec struct {
	// ContentType of the stream, "text/event-stream" when empty.
	ContentType string
	// Event names the schema (component name) of each stream message.
	Event string
}

// Op declares one HTTP operation.
type Op struct {
	ID          string                                  // "session.create"
	Method      string                                  // "POST"
	Path        string                                  // "/api/session"
	Request     any                                     // zero value of the request body type, or nil
	Query       any                                     // query parameter struct, or nil
	Response    map[int]any                             // status -> zero value of the response type (nil value: no body)
	Errors      []int                                   // statuses that return ErrorBody
	Stream      *StreamSpec                             // set for SSE routes
	MaxBody     int64                                   // request body limit in bytes; 0 means the default
	Public      bool                                    // skips auth (only /api/info-style routes)
	Refine      func(request, query *jsonschema.Schema) // optional: add ranges and enums the Go types cannot express
	Description string                                  // optional: OpenAPI operation description
}

// ErrorStatuses are the statuses an Op may list in Errors, one per ErrorBody code.
var ErrorStatuses = map[int]bool{
	http.StatusBadRequest:            true, // validation_failed
	http.StatusUnauthorized:          true, // unauthorized
	http.StatusForbidden:             true, // forbidden
	http.StatusNotFound:              true, // not_found
	http.StatusRequestEntityTooLarge: true, // payload_too_large
	http.StatusConflict:              true, // conflict, unauthenticated_provider, session_busy_elsewhere
	http.StatusInternalServerError:   true, // storage_failed
	http.StatusServiceUnavailable:    true, // unavailable
	http.StatusBadGateway:            true, // bad_gateway
}

var methods = map[string]bool{
	http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true,
}

// Pattern is the net/http ServeMux pattern of the operation.
func (o Op) Pattern() string { return o.Method + " " + o.Path }

// Validate reports every problem with the declaration.
func (o Op) Validate() error {
	var p []string
	if o.ID == "" {
		p = append(p, "empty id")
	}
	if !methods[o.Method] {
		p = append(p, fmt.Sprintf("unsupported method %q", o.Method))
	}
	if !strings.HasPrefix(o.Path, "/") {
		p = append(p, fmt.Sprintf("path %q must start with /", o.Path))
	}
	if o.Stream == nil && len(o.Response) == 0 {
		p = append(p, "no response declared")
	}
	for s := range o.Response {
		if s < 200 || s > 399 {
			p = append(p, fmt.Sprintf("response status %d is not 2xx/3xx", s))
		}
	}
	for _, s := range o.Errors {
		if !ErrorStatuses[s] {
			p = append(p, fmt.Sprintf("error status %d has no ErrorBody code", s))
		}
	}
	if o.Request != nil && (o.Method == http.MethodGet || o.Method == http.MethodDelete) {
		p = append(p, o.Method+" cannot carry a request body")
	}
	if len(p) == 0 {
		return nil
	}
	return fmt.Errorf("op %q: %s", o.ID, strings.Join(p, "; "))
}

// ValidateTable checks every Op and that IDs and patterns are unique.
func ValidateTable(ops []Op) error {
	var p []string
	ids, pats := map[string]bool{}, map[string]bool{}
	for _, o := range ops {
		if err := o.Validate(); err != nil {
			p = append(p, err.Error())
		}
		if ids[o.ID] {
			p = append(p, fmt.Sprintf("duplicate id %q", o.ID))
		}
		if pats[o.Pattern()] {
			p = append(p, fmt.Sprintf("duplicate route %q", o.Pattern()))
		}
		ids[o.ID], pats[o.Pattern()] = true, true
	}
	if len(p) == 0 {
		return nil
	}
	sort.Strings(p)
	return fmt.Errorf("contract: %s", strings.Join(p, "; "))
}
