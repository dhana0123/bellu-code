package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ExaEndpoint is Exa's public MCP endpoint. It answers without a key; a
// key raises the limits.
const ExaEndpoint = "https://mcp.exa.ai/mcp"

// Exa searches through Exa's MCP endpoint with one stateless tools/call
// request.
type Exa struct {
	// Endpoint defaults to ExaEndpoint.
	Endpoint string
	// Key returns the optional API key; nil or "" searches without one.
	Key func() string
	// Client defaults to http.DefaultClient; the Service bounds each call.
	Client *http.Client
}

func (*Exa) ID() string   { return "exa" }
func (*Exa) Name() string { return "Exa" }

// Search asks Exa for MaxResults results.
func (e *Exa) Search(ctx context.Context, query string) ([]Result, error) {
	key := ""
	if e.Key != nil {
		key = e.Key()
	}
	ep := e.Endpoint
	if ep == "" {
		ep = ExaEndpoint
	}
	u, err := url.Parse(ep)
	if err != nil {
		return nil, errors.New("Exa endpoint is not a valid URL")
	}
	if key != "" {
		q := u.Query()
		q.Set("exaApiKey", key)
		u.RawQuery = q.Encode()
	}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "web_search_exa",
			"arguments": map[string]any{"query": query, "numResults": MaxResults},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, requestError(e.Name(), err, key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := client(e.Client).Do(req)
	if err != nil {
		return nil, requestError(e.Name(), err, key)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, statusError(e.Name(), resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, requestError(e.Name(), err, key)
	}
	if len(raw) > maxBody {
		return nil, fmt.Errorf("Exa answer is larger than %d bytes", maxBody)
	}
	text, err := exaText(raw)
	if err != nil {
		if key != "" {
			return nil, errors.New(strings.ReplaceAll(err.Error(), key, "[redacted]"))
		}
		return nil, err
	}
	return parseExa(text), nil
}

type rpcAnswer struct {
	Result *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// exaText reads the JSON-RPC answer, sent as plain JSON or as an event
// stream, and returns its text content.
func exaText(raw []byte) (string, error) {
	payloads := [][]byte{bytes.TrimSpace(raw)}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if d, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte("data:")); ok {
			payloads = append(payloads, bytes.TrimSpace(d))
		}
	}
	for _, p := range payloads {
		if len(p) == 0 || p[0] != '{' {
			continue
		}
		var a rpcAnswer
		if json.Unmarshal(p, &a) != nil {
			continue
		}
		if a.Error != nil {
			return "", fmt.Errorf("Exa search failed: %s", clip(a.Error.Message, 200))
		}
		if a.Result == nil {
			continue
		}
		var parts []string
		for _, c := range a.Result.Content {
			if c.Type == "text" && c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		if a.Result.IsError {
			return "", fmt.Errorf("Exa search failed: %s", clip(strings.Join(parts, " "), 200))
		}
		return strings.Join(parts, "\n\n---\n\n"), nil
	}
	return "", errors.New("Exa sent an answer that could not be read")
}

// parseExa turns Exa's text into results. The text is either a JSON object
// with a results list or blocks of "Field: value" lines split by "---"
// lines; a block without a URL is skipped.
func parseExa(text string) []Result {
	if t := strings.TrimSpace(text); strings.HasPrefix(t, "{") {
		var doc struct {
			Results []struct {
				Title     string `json:"title"`
				URL       string `json:"url"`
				Text      string `json:"text"`
				Summary   string `json:"summary"`
				Published string `json:"publishedDate"`
			} `json:"results"`
		}
		if json.Unmarshal([]byte(t), &doc) == nil {
			out := make([]Result, 0, len(doc.Results))
			for _, r := range doc.Results {
				if r.URL == "" {
					continue
				}
				snip := r.Text
				if snip == "" {
					snip = r.Summary
				}
				out = append(out, Result{Title: r.Title, URL: r.URL, Snippet: strings.TrimSpace(snip), Published: parseDate(r.Published)})
			}
			return out
		}
	}
	var out []Result
	for _, block := range splitBlocks(text) {
		var r Result
		var body []string
		inBody := false
		for _, line := range strings.Split(block, "\n") {
			if inBody {
				body = append(body, line)
				continue
			}
			name, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			switch strings.TrimSpace(name) {
			case "Title":
				if value != "N/A" {
					r.Title = value
				}
			case "URL":
				r.URL = value
			case "Published", "Published Date":
				r.Published = parseDate(value)
			case "Text", "Highlights", "Summary":
				inBody = true
				if value != "" {
					body = append(body, value)
				}
			}
		}
		if r.URL == "" {
			continue
		}
		r.Snippet = strings.TrimSpace(strings.Join(body, "\n"))
		out = append(out, r)
	}
	return out
}

func splitBlocks(text string) []string {
	var blocks []string
	var cur []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "---" {
			blocks = append(blocks, strings.Join(cur, "\n"))
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	return append(blocks, strings.Join(cur, "\n"))
}

// parseDate reads an RFC 3339 or RFC 1123 time or a plain date into Unix milliseconds;
// zero when it cannot.
func parseDate(v string) int64 {
	v = strings.TrimSpace(v)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02", time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return http.DefaultClient
}
