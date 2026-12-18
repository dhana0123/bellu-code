package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/google/jsonschema-go/jsonschema"
)

// QuestionName is the tool name the model calls.
const QuestionName = "question"

// QuestionAsker blocks until the user settles a question;
// *question.Manager implements it.
type QuestionAsker interface {
	Ask(ctx context.Context, r question.Request) (question.Reply, error)
}

// Question asks the user one to four questions and waits for the answers.
type Question struct {
	asker QuestionAsker
}

// NewQuestion builds the question tool on an asker.
func NewQuestion(a QuestionAsker) *Question { return &Question{asker: a} }

func (*Question) Name() string { return QuestionName }

func (*Question) Description() string {
	return "Ask the user up to 4 short questions and wait for the answers. " +
		"Use it when a choice is truly the user's to make: an unclear requirement, a trade-off between approaches, or a preference you cannot infer from the code.\n" +
		"- Give each question a short header (at most 30 characters) and a clear question text.\n" +
		"- Offer up to 8 options; the user can always type a different answer, so do not add an \"other\" option.\n" +
		"- Set `multiple` when more than one option may be picked.\n" +
		"- Put the option you suggest first and mark it as suggested in its label.\n" +
		"- Do not ask what you can find out yourself by reading the project."
}

func (*Question) InputSchema() *jsonschema.Schema {
	one, maxItems, maxOpts, maxHeader := 1, question.MaxItems, question.MaxOptions, question.MaxHeader
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"questions": {
				Type:        "array",
				Description: "The questions to ask, 1 to 4",
				MinItems:    &one,
				MaxItems:    &maxItems,
				Items: &jsonschema.Schema{
					Type: "object",
					Properties: map[string]*jsonschema.Schema{
						"header": {Type: "string", MaxLength: &maxHeader, Description: "Short label shown above the question"},
						"text":   {Type: "string", MinLength: &one, Description: "The full question"},
						"options": {
							Type:        "array",
							MaxItems:    &maxOpts,
							Description: "Choices to offer; may be empty for a free-text question",
							Items: &jsonschema.Schema{
								Type: "object",
								Properties: map[string]*jsonschema.Schema{
									"label":       {Type: "string", MinLength: &one, Description: "Text of the choice"},
									"description": {Type: "string", Description: "What picking this choice means"},
								},
								Required: []string{"label"},
							},
						},
						"multiple": {Type: "boolean", Description: "Allow picking more than one option"},
					},
					Required: []string{"header", "text"},
				},
			},
		},
		Required: []string{"questions"},
	}
}

func (*Question) Target(json.RawMessage) (Target, error) { return Target{}, nil }

func (q *Question) Run(ctx context.Context, call Call) (Result, error) {
	var in struct {
		Questions []question.Item `json:"questions"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if q.asker == nil {
		return ErrorResult("questions are not available in this session"), nil
	}
	for i := range in.Questions {
		if in.Questions[i].Options == nil {
			in.Questions[i].Options = []question.Option{}
		}
	}
	reply, err := q.asker.Ask(ctx, question.Request{
		SessionID: call.SessionID, CallID: call.ID, Kind: question.KindQuestion, Items: in.Questions,
	})
	var withMsg *question.DismissedWithMessage
	switch {
	case errors.As(err, &withMsg):
		return ErrorResult("%s", withMsg.Message), nil
	case errors.Is(err, question.ErrDismissed):
		return Result{}, ErrDeclined
	case err != nil:
		return Result{}, err
	}
	answers := make([][]string, len(in.Questions))
	for i := range answers {
		if i < len(reply.Answers) && reply.Answers[i] != nil {
			answers[i] = reply.Answers[i]
		} else {
			answers[i] = []string{}
		}
	}
	return Result{Text: FormatAnswers(in.Questions, answers), Metadata: map[string]any{"answers": answers}}, nil
}

// FormatAnswers is the tool result: each question with its answers joined
// by ", ", or "Unanswered" when the user gave none.
func FormatAnswers(items []question.Item, answers [][]string) string {
	var b strings.Builder
	b.WriteString("The user replied:\n")
	for i, it := range items {
		ans := "Unanswered"
		if i < len(answers) && len(answers[i]) > 0 {
			ans = strings.Join(answers[i], ", ")
		}
		fmt.Fprintf(&b, "%d. %s\n   Answer: %s\n", i+1, it.Text, ans)
	}
	b.WriteString("Continue with these answers in mind.")
	return b.String()
}
