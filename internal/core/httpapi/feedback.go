package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/google/jsonschema-go/jsonschema"
)

// FeedbackRequest is the body of PUT /api/session/{id}/message/{message_id}/feedback.
type FeedbackRequest struct {
	Value string `json:"value" jsonschema:"good or bad"`
}

func feedbackEnum(s *jsonschema.Schema) {
	if p := s.Properties["value"]; p != nil {
		p.Enum = []any{"good", "bad"}
	}
}

func init() {
	declare(
		contract.Op{ID: "message.feedback.set", Method: "PUT", Path: "/api/session/{id}/message/{message_id}/feedback",
			Request: FeedbackRequest{}, Response: map[int]any{200: session.Feedback{}}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) { feedbackEnum(req) }},
		contract.Op{ID: "message.feedback.delete", Method: "DELETE", Path: "/api/session/{id}/message/{message_id}/feedback",
			Response: map[int]any{204: nil}, Errors: []int{404}},
		contract.Op{ID: "message.feedback.list", Method: "GET", Path: "/api/session/{id}/feedback",
			Response: map[int]any{200: DataList[session.Feedback]{}}, Errors: []int{404}},
	)
}

// assistantMessage checks that the session exists and that the message is an
// assistant message of it. Anything else counts as an unknown message.
func (c *Core) assistantMessage(ctx context.Context, sessionID, messageID string) error {
	msgs, err := c.d.Store.Messages(ctx, sessionID)
	if err != nil {
		return err
	}
	if _, err := c.d.Store.GetSession(ctx, sessionID); err != nil {
		return err
	}
	for _, m := range msgs {
		if m.Message.ID == messageID && m.Message.Role == session.RoleAssistant {
			return nil
		}
	}
	return notFound(fmt.Sprintf("message %s", messageID))
}

func (c *Core) messageFeedbackSet(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[FeedbackRequest](r)
	if err != nil {
		return err
	}
	if req.Value != "good" && req.Value != "bad" {
		return &ValidationError{Message: "value must be good or bad", Fields: []FieldError{{Path: "value", Reason: "invalid"}}}
	}
	id, mid := r.PathValue("id"), r.PathValue("message_id")
	if err := c.assistantMessage(r.Context(), id, mid); err != nil {
		return err
	}
	f, err := c.d.Store.SetMessageFeedback(r.Context(), id, mid, req.Value)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, f)
}

func (c *Core) messageFeedbackDelete(w http.ResponseWriter, r *http.Request) error {
	id, mid := r.PathValue("id"), r.PathValue("message_id")
	if err := c.assistantMessage(r.Context(), id, mid); err != nil {
		return err
	}
	if err := c.d.Store.DeleteMessageFeedback(r.Context(), id, mid); err != nil {
		return err
	}
	return noContent(w)
}

func (c *Core) messageFeedbackList(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return err
	}
	fs, err := c.d.Store.ListMessageFeedback(r.Context(), id)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(fs))
}
