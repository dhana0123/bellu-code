package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/dhana0123/bellu-code/api"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// OpenAPIPath is the route that serves the API_Contract.
const OpenAPIPath = "/openapi.json"

// OpenAPIDocument returns the embedded API_Contract, the bytes of
// api/openapi.json.
func OpenAPIDocument() []byte { return api.OpenAPI }

// OpenAPIHandler serves the embedded API_Contract.
func OpenAPIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc := api.OpenAPI
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Content-Length", strconv.Itoa(len(doc)))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(doc)
	})
}

// MountOpenAPI registers GET /openapi.json on mux. auth wraps the route; nil
// means no wrapper.
func MountOpenAPI(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	h := OpenAPIHandler()
	if auth != nil {
		h = auth(h)
	}
	mux.Handle("GET "+OpenAPIPath, h)
}

// Payloads of the Event_Stream messages. The SSE `event:` field is the type
// and `data:` is the payload; the contract's Event schema pairs them.
type (
	ServerConnectedData struct{}
	ServerHeartbeatData struct {
		Time string `json:"time" jsonschema:"RFC 3339 time of the heartbeat"`
	}
	ServerResyncData struct {
		OldestID uint64 `json:"oldest_id" jsonschema:"Oldest event id still replayable"`
	}
	SessionCreatedData struct {
		Session session.Session `json:"session"`
	}
	SessionUpdatedData struct {
		Session session.Session `json:"session"`
	}
	SessionDeletedData struct {
		SessionID string `json:"session_id"`
	}
	SessionIdleData struct {
		SessionID string `json:"session_id"`
		TurnID    string `json:"turn_id"`
		Outcome   string `json:"outcome"`
	}
	SessionErrorData struct {
		SessionID  string          `json:"session_id"`
		ProviderID string          `json:"provider_id"`
		ModelID    string          `json:"model_id"`
		Error      json.RawMessage `json:"error" jsonschema:"Provider error, or an object with a message"`
	}
	MessageUpdatedData struct {
		Message session.Message `json:"message"`
	}
	MessagePartUpdatedData struct {
		Part session.Part `json:"part"`
	}
	ScanProgressData struct {
		Root string `json:"root"`
		Line string `json:"line"`
	}
	JobUpdatedData struct {
		ID     string `json:"id"`
		Kind   string `json:"kind,omitempty"`
		Status string `json:"status"`
	}
	CodegraphBuildData struct {
		RepoID string `json:"repo_id,omitempty"`
		Status string `json:"status"`
	}
	BSKGStatusData struct {
		Configured bool   `json:"configured"`
		Fresh      bool   `json:"fresh"`
		Failed     bool   `json:"failed"`
		LastError  string `json:"last_error,omitempty"`
	}
)

// EventPayloads maps every Event_Stream message type to a zero value of its
// payload. The OpenAPI generator builds the Event schema from it.
func EventPayloads() map[string]any {
	return map[string]any{
		event.TypeServerConnected:   ServerConnectedData{},
		event.TypeServerHeartbeat:   ServerHeartbeatData{},
		event.TypeServerResync:      ServerResyncData{},
		event.TypeConfigUpdated:     config.UpdatedPayload{},
		event.TypeConfigInvalid:     config.InvalidPayload{},
		event.TypeSessionCreated:    SessionCreatedData{},
		event.TypeSessionUpdated:    SessionUpdatedData{},
		event.TypeSessionDeleted:    SessionDeletedData{},
		event.TypeSessionIdle:       SessionIdleData{},
		event.TypeSessionError:      SessionErrorData{},
		event.TypeMessageUpdated:    MessageUpdatedData{},
		event.TypeMessagePartUpdate: MessagePartUpdatedData{},
		event.TypePermissionAsked:   permission.Request{},
		event.TypePermissionReplied: permission.Replied{},
		event.TypeMCPStatus:         mcp.Status{},
		event.TypeScanProgress:      ScanProgressData{},
		event.TypeJobUpdated:        JobUpdatedData{},
		event.TypeCodegraphBuild:    CodegraphBuildData{},
		event.TypeBSKGStatus:        BSKGStatusData{},
	}
}
