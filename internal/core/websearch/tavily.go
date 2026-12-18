package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// TavilyEndpoint is Tavily's search API.
const TavilyEndpoint = "https://api.tavily.com/search"

// Tavily searches through Tavily's search API. It needs an API key.
type Tavily struct {
	// Endpoint defaults to TavilyEndpoint.
	Endpoint string
	// Key returns the API key.
	Key func() string
	// Client defaults to http.DefaultClient; the Service bounds each call.
	Client *http.Client
}

func (*Tavily) ID() string   { return "tavily" }
func (*Tavily) Name() string { return "Tavily" }

// Ready reports whether a key is set.
func (t *Tavily) Ready() bool { return t.key() != "" }

func (t *Tavily) key() string {
	if t.Key == nil {
		return ""
	}
	return t.Key()
}

// Search asks Tavily for MaxResults results.
func (t *Tavily) Search(ctx context.Context, query string) ([]Result, error) {
	key := t.key()
	if key == "" {
		return nil, errors.New("Tavily needs an API key: store one for tavily or set TAVILY_API_KEY")
	}
	ep := t.Endpoint
	if ep == "" {
		ep = TavilyEndpoint
	}
	body, _ := json.Marshal(map[string]any{
		"query": query, "search_depth": "basic", "max_results": MaxResults,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(body))
	if err != nil {
		return nil, requestError(t.Name(), err, key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client(t.Client).Do(req)
	if err != nil {
		return nil, requestError(t.Name(), err, key)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, statusError(t.Name(), resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, requestError(t.Name(), err, key)
	}
	if len(raw) > maxBody {
		return nil, fmt.Errorf("Tavily answer is larger than %d bytes", maxBody)
	}
	var doc struct {
		Results []struct {
			Title     string `json:"title"`
			URL       string `json:"url"`
			Content   string `json:"content"`
			Published string `json:"published_date"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("Tavily sent an answer that could not be read")
	}
	out := make([]Result, 0, len(doc.Results))
	for _, r := range doc.Results {
		if r.URL == "" {
			continue
		}
		out = append(out, Result{Title: r.Title, URL: r.URL, Snippet: r.Content, Published: parseDate(r.Published)})
	}
	return out, nil
}
