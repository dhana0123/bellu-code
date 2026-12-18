package httpapi

import (
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/google/jsonschema-go/jsonschema"
)

// QuestionListQuery filters GET /api/question.
type QuestionListQuery struct {
	Session string `json:"session,omitempty" jsonschema:"Only questions of this session"`
}

// QuestionReplyBody is the body of a question reply.
type QuestionReplyBody struct {
	Answers [][]string `json:"answers" jsonschema:"One answer list per item, in item order; any typed text is accepted"`
}

// QuestionDismissBody is the body of a question dismissal.
type QuestionDismissBody struct {
	// Message, when set, goes back to the model and the turn continues.
	Message string `json:"message,omitempty" jsonschema:"Note for the model; without it the turn ends"`
}

func init() {
	declare(
		contract.Op{ID: "question.list", Method: "GET", Path: "/api/question", Query: QuestionListQuery{},
			Response: map[int]any{200: DataList[question.Request]{}}, Errors: []int{400}},
		contract.Op{ID: "question.reply", Method: "POST", Path: "/api/session/{id}/question/{question_id}/reply",
			Request: QuestionReplyBody{}, Response: map[int]any{204: nil}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				max := question.MaxAnswer
				if a := req.Properties["answers"]; a != nil && a.Items != nil && a.Items.Items != nil {
					a.Items.Items.MaxLength = &max
				}
			}},
		contract.Op{ID: "question.dismiss", Method: "POST", Path: "/api/session/{id}/question/{question_id}/dismiss",
			Request: QuestionDismissBody{}, Response: map[int]any{204: nil}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				max := question.MaxAnswer
				req.Properties["message"].MaxLength = &max
			}},
	)
}

// questionError maps the question sentinels to API errors.
func questionError(err error) error {
	switch {
	case errors.Is(err, question.ErrNotFound):
		return &codedError{code: CodeNotFound, message: err.Error()}
	case errors.Is(err, question.ErrBadReply):
		return &ValidationError{Message: err.Error(), Fields: []FieldError{{Path: "body.answers", Reason: "count"}}}
	}
	return err
}

func (c *Core) questionList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[QuestionListQuery](r)
	if err != nil {
		return err
	}
	var items []question.Request
	if c.d.Questions != nil {
		items = c.d.Questions.List(q.Session)
	}
	return ok(w, http.StatusOK, list(items))
}

// pendingQuestion returns the id of a pending question of the path session.
// A question of another session counts as unknown.
func (c *Core) pendingQuestion(r *http.Request) (string, error) {
	if c.d.Questions == nil {
		return "", questionError(question.ErrNotFound)
	}
	id := r.PathValue("question_id")
	p, found := c.d.Questions.Get(id)
	if !found || p.SessionID != r.PathValue("id") {
		return "", questionError(question.ErrNotFound)
	}
	return id, nil
}

func (c *Core) questionReply(w http.ResponseWriter, r *http.Request) error {
	body, err := DecodeBody[QuestionReplyBody](r)
	if err != nil {
		return err
	}
	id, err := c.pendingQuestion(r)
	if err != nil {
		return err
	}
	if err := c.d.Questions.Answer(id, question.Reply{Answers: body.Answers}); err != nil {
		return questionError(err)
	}
	return noContent(w)
}

func (c *Core) questionDismiss(w http.ResponseWriter, r *http.Request) error {
	body, err := DecodeBody[QuestionDismissBody](r)
	if err != nil {
		return err
	}
	id, err := c.pendingQuestion(r)
	if err != nil {
		return err
	}
	if err := c.d.Questions.Dismiss(id, body.Message); err != nil {
		if errors.Is(err, question.ErrBadReply) {
			return invalid("body.message", "too_long")
		}
		return questionError(err)
	}
	return noContent(w)
}
