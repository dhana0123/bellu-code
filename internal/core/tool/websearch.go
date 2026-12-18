package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/websearch"
	"github.com/google/jsonschema-go/jsonschema"
)

// WebSearchName is the tool name the model calls.
const WebSearchName = "websearch"

// TargetQuery marks a search query target. Permission rules match the
// query text; allow-always saves "*".
const TargetQuery TargetKind = "query"

// WebSearcher runs one search for a session; *websearch.Service
// implements it.
type WebSearcher interface {
	Search(ctx context.Context, sessionID, query string) (string, []websearch.Result, error)
}

// WebSearch searches the web through the backend the user allowed.
type WebSearch struct {
	searcher WebSearcher
}

// NewWebSearch builds the websearch tool. A nil searcher makes every call
// fail with an error result.
func NewWebSearch(s WebSearcher) *WebSearch { return &WebSearch{searcher: s} }

func (*WebSearch) Name() string { return WebSearchName }

func (*WebSearch) Description() string {
	return "Search the web and get back titles, links and short excerpts of the best matches. " +
		"Use it for information that may be newer than your training data or that the project does not hold, " +
		"then open promising links with webfetch.\n" +
		fmt.Sprintf("It is %d now; put the year in queries about recent events or releases.", time.Now().Year())
}

func (*WebSearch) InputSchema() *jsonschema.Schema {
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"query": {Type: "string", MinLength: &one, Description: "What to search for"},
		},
		Required: []string{"query"},
	}
}

type webSearchInput struct {
	Query string `json:"query"`
}

func (*WebSearch) Target(input json.RawMessage) (Target, error) {
	var in webSearchInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetQuery, Value: in.Query}, nil
}

func (w *WebSearch) Run(ctx context.Context, call Call) (Result, error) {
	var in webSearchInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if w.searcher == nil {
		return ErrorResult("web search is not available in this session"), nil
	}
	backend, results, err := w.searcher.Search(ctx, call.SessionID, in.Query)
	meta := map[string]any{}
	if backend != "" {
		meta["backend"] = backend
	}
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case errors.Is(err, websearch.ErrDisabled), errors.Is(err, websearch.ErrCancelled):
		return Result{Text: err.Error(), IsError: true, Metadata: meta}, nil
	default:
		return Result{Text: fmt.Sprintf("Web search for %q failed: %v", in.Query, err), IsError: true, Metadata: meta}, nil
	}
	meta["results"] = len(results)
	return Result{Text: FormatSearchResults(results), Metadata: meta}, nil
}

// FormatSearchResults is the tool result text: one markdown section per
// result with its link, publication date when known, and excerpt.
func FormatSearchResults(results []websearch.Result) string {
	if len(results) == 0 {
		return "The search found nothing. Try other words or a broader query."
	}
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		title := r.Title
		if title == "" {
			title = r.URL
		}
		fmt.Fprintf(&b, "## [%s](%s)", title, r.URL)
		if r.Published > 0 {
			fmt.Fprintf(&b, "\nPublished: %s", time.UnixMilli(r.Published).UTC().Format("2006-01-02"))
		}
		if s := strings.TrimSpace(r.Snippet); s != "" {
			b.WriteString("\n\n")
			b.WriteString(s)
		}
	}
	return b.String()
}
