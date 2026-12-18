package tool

import (
	"context"
	"encoding/json"

	"github.com/google/jsonschema-go/jsonschema"
)

// SeekName is the tool name the model calls.
const SeekName = "seek"

// SeekRetriever looks up known vulnerabilities for a vulnerability-analysis
// plan. The server wires it to the Bellu security knowledge graph; without
// it the seek tool is not offered.
type SeekRetriever interface {
	// Retrieve takes the tool arguments ({plan, top_k}) and returns the
	// result as JSON text, and whether the plan was invalid.
	Retrieve(ctx context.Context, args json.RawMessage) (text string, isError bool)
}

// Seek finds known CVEs and their fix commits for the weaknesses a change
// may introduce. It is read-only.
type Seek struct{ r SeekRetriever }

var _ Offerer = (*Seek)(nil)

// NewSeek builds the seek tool; a nil retriever keeps it off.
func NewSeek(r SeekRetriever) *Seek { return &Seek{r: r} }

func (*Seek) Name() string { return SeekName }

// Offered reports whether the knowledge graph is available.
func (s *Seek) Offered() bool { return s.r != nil }

func (*Seek) Description() string {
	return "Look up known vulnerabilities (CVEs) and the commits that fixed them, for the weaknesses a piece of code may have.\n" +
		"Pass a plan: the code's language, a short reasoning, and one entry per weakness with its CWE id (like CWE-89), " +
		"the root cause in a sentence, and a short code snippet that shows it. The result lists, per weakness, the closest " +
		"known CVEs with their description, severity and fix commits; use them to write or review the code so it avoids the " +
		"same mistakes. Read-only. An invalid plan comes back as an error naming the fields to fix."
}

func (*Seek) InputSchema() *jsonschema.Schema {
	str := func(d string) *jsonschema.Schema { return &jsonschema.Schema{Type: "string", Description: d} }
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"plan": {
				Type:        "object",
				Description: "The vulnerability-analysis plan",
				Properties: map[string]*jsonschema.Schema{
					"language":  str("Programming language of the code, like go or python"),
					"reasoning": str("Why these weaknesses apply, in one or two sentences"),
					"weaknesses": {
						Type:     "array",
						MinItems: &one,
						Items: &jsonschema.Schema{
							Type: "object",
							Properties: map[string]*jsonschema.Schema{
								"cwe_id":       str("CWE id, like CWE-79"),
								"root_cause":   str("The root cause in one sentence"),
								"code_snippet": str("A short snippet of the code that has the weakness"),
							},
							Required: []string{"cwe_id", "root_cause", "code_snippet"},
						},
					},
				},
				Required: []string{"language", "reasoning", "weaknesses"},
			},
			"top_k": {Type: "integer", Description: "How many candidate CVEs to return in total (default chosen by the server)"},
		},
		Required: []string{"plan"},
	}
}

// Target is the tool itself: the plan is not a resource to approve.
func (*Seek) Target(json.RawMessage) (Target, error) {
	return Target{Kind: TargetName, Value: SeekName}, nil
}

func (s *Seek) Run(ctx context.Context, call Call) (Result, error) {
	if s.r == nil {
		return ErrorResult("the security knowledge graph is not configured on this server"), nil
	}
	text, isErr := s.r.Retrieve(ctx, call.Input)
	return Result{Text: text, IsError: isErr}, nil
}
