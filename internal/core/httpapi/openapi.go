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
	"github.com/dhana0123/bellu-code/internal/core/plugin"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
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
	ProjectUpdatedData struct {
		Project ProjectInfo `json:"project"`
	}
	ProjectDeletedData struct {
		ID string `json:"id"`
	}
	SessionDeletedData struct {
		SessionID string `json:"session_id"`
	}
	SessionIdleData struct {
		SessionID string `json:"session_id"`
		TurnID    string `json:"turn_id"`
		Outcome   string `json:"outcome"`
	}
	// SubagentBackgroundData is the payload of subagent.background.started
	// and subagent.background.ended; outcome is set on ended.
	SubagentBackgroundData struct {
		ParentSessionID string `json:"parent_session_id"`
		SessionID       string `json:"session_id"`
		Agent           string `json:"agent"`
		Outcome         string `json:"outcome,omitempty" jsonschema:"completed, aborted or failed"`
	}
	// ShellEventData is the payload of shell.started, shell.updated and
	// shell.exited: the shell Info without output_file.
	ShellEventData struct {
		ID        string `json:"id"`
		PID       int    `json:"pid"`
		Command   string `json:"command"`
		Workdir   string `json:"workdir"`
		SessionID string `json:"session_id"`
		Status    string `json:"status" jsonschema:"running, exited or killed"`
		ExitCode  *int   `json:"exit_code,omitempty"`
		Started   int64  `json:"started" jsonschema:"unix milliseconds"`
		Ended     *int64 `json:"ended,omitempty" jsonschema:"unix milliseconds"`
		Size      int64  `json:"size" jsonschema:"bytes of output written"`
	}
	// TurnStartedData is the payload of turn.started; inbox_id names the
	// item that started the turn.
	TurnStartedData struct {
		SessionID string `json:"session_id"`
		TurnID    string `json:"turn_id"`
		MessageID string `json:"message_id"`
		InboxID   string `json:"inbox_id,omitempty"`
	}
	// StepStartedData is the payload of step.started; step counts the
	// model requests of the turn from 1 (a retry is a new step).
	StepStartedData struct {
		SessionID string `json:"session_id"`
		TurnID    string `json:"turn_id"`
		MessageID string `json:"message_id"`
		Step      int    `json:"step"`
	}
	// StepEndedData is the payload of step.ended, published once the
	// assistant message of the step is complete.
	StepEndedData struct {
		SessionID        string   `json:"session_id"`
		TurnID           string   `json:"turn_id"`
		MessageID        string   `json:"message_id"`
		Step             int      `json:"step"`
		FinishReason     string   `json:"finish_reason" jsonschema:"Model finish reason; empty when the stream did not finish"`
		TokensInput      int64    `json:"tokens_input"`
		TokensOutput     int64    `json:"tokens_output"`
		TokensCacheRead  int64    `json:"tokens_cache_read"`
		TokensCacheWrite int64    `json:"tokens_cache_write"`
		Cost             *float64 `json:"cost,omitempty" jsonschema:"Cost in USD; absent when the model has no prices"`
	}
	// PartDeltaData is the payload of text.delta and reasoning.delta. These
	// are live only: they have no event id and are never replayed;
	// message.part.updated stays the source of truth.
	PartDeltaData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		PartID    string `json:"part_id"`
		Delta     string `json:"delta"`
	}
	// ToolInputStartedData is the payload of tool.input.started: the model
	// began a tool call whose arguments are still arriving. PartID is the
	// id the call's tool part gets once the call is complete.
	ToolInputStartedData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		PartID    string `json:"part_id"`
		CallID    string `json:"call_id"`
		Tool      string `json:"tool"`
	}
	// ToolInputDeltaData is the payload of tool.input.delta, an increment of
	// the raw JSON arguments. Live only, like text.delta.
	ToolInputDeltaData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		PartID    string `json:"part_id"`
		CallID    string `json:"call_id"`
		Delta     string `json:"delta"`
	}
	// ToolOutputDeltaData is the payload of tool.output.delta, an increment
	// of the output of a running shell call. Live only, like text.delta.
	ToolOutputDeltaData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		PartID    string `json:"part_id"`
		Delta     string `json:"delta"`
	}
	// ToolInputEndedData is the payload of tool.input.ended. It follows the
	// message.part.updated of the tool part, or the end of a step whose call
	// never completed.
	ToolInputEndedData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		PartID    string `json:"part_id"`
		CallID    string `json:"call_id"`
	}
	SessionErrorData struct {
		SessionID  string          `json:"session_id"`
		ProviderID string          `json:"provider_id"`
		ModelID    string          `json:"model_id"`
		Error      json.RawMessage `json:"error" jsonschema:"Provider error, or an object with a message"`
	}
	// SessionRetryData is published before the wait of a retry.
	// message_id names the failed attempt; at is the time the retry is
	// scheduled for (Unix milliseconds).
	SessionRetryData struct {
		SessionID string          `json:"session_id"`
		MessageID string          `json:"message_id"`
		Attempt   int             `json:"attempt" jsonschema:"Retry number within the step, from 1"`
		DelayMS   int64           `json:"delay_ms"`
		At        int64           `json:"at"`
		Error     json.RawMessage `json:"error" jsonschema:"Provider error, or an object with a message"`
	}
	MessageUpdatedData struct {
		Message session.Message `json:"message"`
	}
	MessageRemovedData struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
	}
	SessionDiffData struct {
		SessionID string                `json:"session_id"`
		MessageID string                `json:"message_id"`
		Files     []snapshot.FileChange `json:"files"`
	}
	// CompactionData is the payload of the compaction.* events. message_id
	// names the message that holds the summary (compaction.ended); error is
	// set on compaction.failed.
	CompactionData struct {
		SessionID string          `json:"session_id"`
		Reason    string          `json:"reason" jsonschema:"auto (overflow recovery included) or manual"`
		InboxID   string          `json:"inbox_id,omitempty" jsonschema:"The compact item of a manual compaction"`
		MessageID string          `json:"message_id,omitempty"`
		Error     json.RawMessage `json:"error,omitempty" jsonschema:"Provider error, or an object with a message"`
	}
	// InboxItemData is the payload of the inbox.* events.
	InboxItemData struct {
		Item session.InboxItem `json:"item"`
	}
	MessagePartUpdatedData struct {
		Part session.Part `json:"part"`
	}
	ScanProgressData struct {
		Root string `json:"root"`
		Line string `json:"line"`
	}
	// FindingUpdatedData names the findings whose status changed and the
	// project asset they belong to.
	FindingUpdatedData struct {
		IDs     []string `json:"ids"`
		AssetID string   `json:"asset_id,omitempty"`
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
	ScheduleUpdatedData struct {
		Schedule session.Schedule `json:"schedule"`
	}
	ScheduleDeletedData struct {
		ScheduleID string `json:"schedule_id"`
		SessionID  string `json:"session_id"`
	}
	ArtifactUpdatedData struct {
		Artifact session.Artifact `json:"artifact"`
	}
	ArtifactDeletedData struct {
		ArtifactID string `json:"artifact_id"`
		SessionID  string `json:"session_id"`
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
		event.TypeServerConnected:       ServerConnectedData{},
		event.TypeServerHeartbeat:       ServerHeartbeatData{},
		event.TypeServerResync:          ServerResyncData{},
		event.TypeConfigUpdated:         config.UpdatedPayload{},
		event.TypeConfigInvalid:         config.InvalidPayload{},
		event.TypeSessionCreated:        SessionCreatedData{},
		event.TypeSessionUpdated:        SessionUpdatedData{},
		event.TypeSessionDeleted:        SessionDeletedData{},
		event.TypeProjectUpdated:        ProjectUpdatedData{},
		event.TypeProjectDeleted:        ProjectDeletedData{},
		event.TypeSessionIdle:           SessionIdleData{},
		event.TypeTurnStarted:           TurnStartedData{},
		event.TypeSubagentStarted:       SubagentBackgroundData{},
		event.TypeSubagentEnded:         SubagentBackgroundData{},
		event.TypeShellStarted:          ShellEventData{},
		event.TypeShellUpdated:          ShellEventData{},
		event.TypeShellExited:           ShellEventData{},
		event.TypeStepStarted:           StepStartedData{},
		event.TypeStepEnded:             StepEndedData{},
		event.TypeTextDelta:             PartDeltaData{},
		event.TypeReasoningDelta:        PartDeltaData{},
		event.TypeToolInputStarted:      ToolInputStartedData{},
		event.TypeToolInputDelta:        ToolInputDeltaData{},
		event.TypeToolInputEnded:        ToolInputEndedData{},
		event.TypeToolOutputDelta:       ToolOutputDeltaData{},
		event.TypeSessionError:          SessionErrorData{},
		event.TypeSessionRetry:          SessionRetryData{},
		event.TypeMessageUpdated:        MessageUpdatedData{},
		event.TypeMessagePartUpdate:     MessagePartUpdatedData{},
		event.TypeMessageRemoved:        MessageRemovedData{},
		event.TypeSessionDiff:           SessionDiffData{},
		event.TypeInboxAdded:            InboxItemData{},
		event.TypeInboxChanged:          InboxItemData{},
		event.TypeInboxDelivered:        InboxItemData{},
		event.TypeInboxRemoved:          InboxItemData{},
		event.TypeCompactionStarted:     CompactionData{},
		event.TypeCompactionEnded:       CompactionData{},
		event.TypeCompactionFailed:      CompactionData{},
		event.TypePermissionAsked:       permission.Request{},
		event.TypePermissionReplied:     permission.Replied{},
		event.TypePermissionRuleSaved:   permission.Rule{},
		event.TypePermissionRuleRemoved: permission.Rule{},
		event.TypeQuestionAsked:         question.Request{},
		event.TypeQuestionReplied:       question.Replied{},
		event.TypeMCPStatus:             mcp.Status{},
		event.TypeScanProgress:          ScanProgressData{},
		event.TypeJobUpdated:            JobUpdatedData{},
		event.TypeFindingUpdated:        FindingUpdatedData{},
		event.TypeCodegraphBuild:        CodegraphBuildData{},
		event.TypeScheduleUpdated:       ScheduleUpdatedData{},
		event.TypeScheduleDeleted:       ScheduleDeletedData{},
		event.TypeArtifactUpdated:       ArtifactUpdatedData{},
		event.TypeArtifactDeleted:       ArtifactDeletedData{},
		event.TypePluginStatus:          plugin.Status{},
		event.TypeBSKGStatus:            BSKGStatusData{},
	}
}
