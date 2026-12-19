package httpapi

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// SessionShellRequest is the body of POST /api/session/{id}/shell.
type SessionShellRequest struct {
	Command string `json:"command" jsonschema:"The shell command, without the leading !"`
}

// SessionShellResponse is the response of POST /api/session/{id}/shell.
type SessionShellResponse struct {
	UserMessageID      string `json:"user_message_id" jsonschema:"The stored user message, with the text !<command>"`
	AssistantMessageID string `json:"assistant_message_id" jsonschema:"The stored assistant message holding the shell tool part"`
	PartID             string `json:"part_id" jsonschema:"The tool part with the command and its output"`
}

func init() {
	declare(contract.Op{ID: "session.shell", Method: "POST", Path: "/api/session/{id}/shell",
		Request: SessionShellRequest{}, Response: map[int]any{200: SessionShellResponse{}}, Errors: []int{400, 403, 404, 409}})
}

var errShellNotAllowed = &codedError{code: CodeForbidden, message: "the permission rules do not allow this command"}

// sessionShell runs a user-typed shell command through the Toolbox, without
// a model turn, and stores the exchange as a user message and an assistant
// message with one shell tool part. A denied command stores nothing.
func (c *Core) sessionShell(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionShellRequest](r)
	if err != nil {
		return err
	}
	cmd := strings.TrimSpace(req.Command)
	if cmd == "" {
		return invalid("command", "must not be empty")
	}
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if c.busy(sess.ID) {
		return agent.ErrBusy
	}
	if c.d.Runner.Tools == nil {
		return &codedError{code: CodeConflict, message: "tools are not available"}
	}
	input, _ := json.Marshal(tool.ShellInput{Command: cmd})
	scope := agent.CallScope{SessionID: sess.ID, ProjectID: sess.ProjectID, Agent: sess.Agent,
		Permissions: agent.Agents(c.cfg())[sess.Agent].Permissions, Directory: sess.Directory}
	call := provider.ToolCall{ID: "call_" + randomSuffix(), Name: tool.ShellName, Arguments: input}
	start := time.Now().UnixMilli()
	out, err := c.d.Runner.Tools.Run(agent.WithCallScope(r.Context(), scope), call, nil)
	var corrected *agent.CorrectedError
	if errors.Is(err, agent.ErrDenied) || errors.Is(err, agent.ErrRejected) || errors.As(err, &corrected) {
		return errShellNotAllowed
	}
	if r.Context().Err() != nil {
		return r.Context().Err()
	}
	data := map[string]any{"tool": tool.ShellName, "input": json.RawMessage(input), "status": "completed",
		"time_start": start, "time_end": time.Now().UnixMilli()}
	if err != nil {
		data["status"], data["error"] = "error", err.Error()
	} else if out.Text != "" {
		data["output"] = out.Text
	}
	if len(out.Metadata) > 0 {
		data["metadata"] = out.Metadata
	}
	if out.Spill != nil {
		data["spill"] = out.Spill
	}
	raw, _ := json.Marshal(data)
	text, _ := json.Marshal(map[string]any{"text": "!" + cmd})
	turnID := "trn_" + randomSuffix()
	userID, asstID, partID := session.NewMessageID(), session.NewMessageID(), session.NewPartID()
	ctx, st := r.Context(), c.d.Store
	if err := st.AppendMessage(ctx, session.Message{ID: userID, SessionID: sess.ID, Role: session.RoleUser,
		TurnID: turnID, Agent: sess.Agent}); err != nil {
		return err
	}
	if err := st.UpsertPart(ctx, session.Part{ID: session.NewPartID(), MessageID: userID, Type: session.PartText, Data: text}); err != nil {
		return err
	}
	if err := st.AppendMessage(ctx, session.Message{ID: asstID, SessionID: sess.ID, Role: session.RoleAssistant,
		TurnID: turnID, Agent: sess.Agent, Outcome: session.OutcomeCompleted}); err != nil {
		return err
	}
	if err := st.UpsertPart(ctx, session.Part{ID: partID, MessageID: asstID, Type: session.PartTool, CallID: call.ID, Data: raw}); err != nil {
		return err
	}
	return ok(w, http.StatusOK, SessionShellResponse{UserMessageID: userID, AssistantMessageID: asstID, PartID: partID})
}

func randomSuffix() string {
	const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}
