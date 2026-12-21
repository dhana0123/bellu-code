// Package osv is the OSV.dev client used by the basic vulnerability source.
//
// Requests carry only package identity: name, ecosystem and version. The
// constructor takes no project, path or account argument, and the response
// structs have no severity fields, so severity data cannot flow through.
package osv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the public OSV API.
	DefaultBaseURL = "https://api.osv.dev"
	// MaxBatch is the largest number of queries sent in one querybatch call.
	MaxBatch = 1000
	// MaxResponseBytes caps every response body.
	MaxResponseBytes = 8 << 20
	// RequestTimeout bounds one attempt.
	RequestTimeout = 10 * time.Second
	// MaxAttempts is the total attempts per request (1 try plus 2 retries).
	MaxAttempts = 3
	// maxPages bounds pagination of a single query.
	maxPages = 100
)

// ErrNoEcosystem is the per-query error for a Query with an empty Ecosystem.
var ErrNoEcosystem = errors.New("osv: query has no ecosystem")

var idPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// ValidID reports whether id is safe to place in a /v1/vulns/{id} path.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Cause classifies a failed request.
type Cause string

const (
	CauseTimeout    Cause = "timeout"
	CauseConnection Cause = "connection_failure"
	CauseOSVError   Cause = "osv_error"
)

// Error is returned when a request fails after all attempts.
type Error struct {
	Cause  Cause
	Status int // HTTP status for CauseOSVError, else 0
	Err    error
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("osv: %s (status %d)", e.Cause, e.Status)
	}
	return fmt.Sprintf("osv: %s: %v", e.Cause, e.Err)
}
func (e *Error) Unwrap() error { return e.Err }

// Options configures a Client. All fields are optional.
type Options struct {
	BaseURL string       // default DefaultBaseURL
	HTTP    *http.Client // default a plain client; redirects are always refused
	Version string       // bellu version for the User-Agent
	Timeout time.Duration
	// Sleep waits d or returns ctx.Err(). Default honours the context.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Client talks to OSV.dev.
type Client struct {
	base    string
	http    *http.Client
	ua      string
	timeout time.Duration
	sleep   func(context.Context, time.Duration) error
}

// New builds a Client.
func New(o Options) *Client {
	c := &Client{base: strings.TrimRight(o.BaseURL, "/"), ua: "bellu/" + o.Version, timeout: o.Timeout, sleep: o.Sleep}
	if c.base == "" {
		c.base = DefaultBaseURL
	}
	if c.timeout <= 0 {
		c.timeout = RequestTimeout
	}
	if c.sleep == nil {
		c.sleep = sleepCtx
	}
	hc := http.Client{}
	if o.HTTP != nil {
		hc = *o.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &hc
	return c
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Query identifies one package version.
type Query struct{ Name, Ecosystem, Version string }

// QueryResult is the answer for the Query at the same index.
type QueryResult struct {
	IDs []string // distinct advisory ids; empty with Err == nil means no vulnerabilities
	Err error    // *Error when the lookup failed
}

type wirePackage struct {
	Name      string `json:"name"`
	Ecosystem string `json:"ecosystem"`
}
type wireQuery struct {
	Package   wirePackage `json:"package"`
	Version   string      `json:"version"`
	PageToken string      `json:"page_token,omitempty"`
}
type batchRequest struct {
	Queries []wireQuery `json:"queries"`
}
type batchResponse struct {
	Results []struct {
		Vulns []struct {
			ID string `json:"id"`
		} `json:"vulns"`
		NextPageToken string `json:"next_page_token"`
	} `json:"results"`
}

// QueryBatch looks up every query, in chunks of MaxBatch, following
// next_page_token. The result slice has one entry per query. A cancelled
// context aborts and returns ctx.Err().
func (c *Client) QueryBatch(ctx context.Context, qs []Query) ([]QueryResult, error) {
	out := make([]QueryResult, len(qs))
	seen := make([]map[string]bool, len(qs))
	type item struct {
		idx   int
		token string
		page  int
	}
	pending := make([]item, 0, len(qs))
	for i := range qs {
		if qs[i].Ecosystem == "" {
			// Unsupported ecosystems are never sent to OSV.
			out[i].Err = ErrNoEcosystem
			continue
		}
		pending = append(pending, item{idx: i})
	}
	for len(pending) > 0 {
		var next []item
		for start := 0; start < len(pending); start += MaxBatch {
			end := min(start+MaxBatch, len(pending))
			chunk := pending[start:end]
			req := batchRequest{Queries: make([]wireQuery, len(chunk))}
			for j, it := range chunk {
				q := qs[it.idx]
				req.Queries[j] = wireQuery{Package: wirePackage{Name: q.Name, Ecosystem: q.Ecosystem}, Version: q.Version, PageToken: it.token}
			}
			body, err := json.Marshal(req)
			if err != nil {
				return nil, err
			}
			var resp batchResponse
			if err := c.do(ctx, http.MethodPost, "/v1/querybatch", body, &resp); err != nil {
				if cerr := ctx.Err(); cerr != nil {
					return nil, cerr
				}
				for _, it := range chunk {
					out[it.idx].Err = err
				}
				continue
			}
			if len(resp.Results) != len(chunk) {
				bad := &Error{Cause: CauseOSVError, Err: fmt.Errorf("got %d results for %d queries", len(resp.Results), len(chunk))}
				for _, it := range chunk {
					out[it.idx].Err = bad
				}
				continue
			}
			for j, it := range chunk {
				r := resp.Results[j]
				if seen[it.idx] == nil {
					seen[it.idx] = map[string]bool{}
				}
				for _, v := range r.Vulns {
					if v.ID != "" && !seen[it.idx][v.ID] {
						seen[it.idx][v.ID] = true
						out[it.idx].IDs = append(out[it.idx].IDs, v.ID)
					}
				}
				if r.NextPageToken != "" {
					if it.page+1 >= maxPages {
						out[it.idx].Err = &Error{Cause: CauseOSVError, Err: errors.New("too many result pages")}
						continue
					}
					next = append(next, item{idx: it.idx, token: r.NextPageToken, page: it.page + 1})
				}
			}
		}
		pending = next
	}
	return out, nil
}

// Affected is one affected-package entry of a vulnerability record.
type Affected struct {
	Package struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	Ranges []struct {
		Events []struct {
			Fixed string `json:"fixed"`
		} `json:"events"`
	} `json:"ranges"`
}

// Vuln is the part of an OSV record the basic source uses. It deliberately
// has no severity, CVSS or database_specific fields.
type Vuln struct {
	ID       string     `json:"id"`
	Summary  string     `json:"summary"`
	Aliases  []string   `json:"aliases"`
	Affected []Affected `json:"affected"`
}

// FixedVersions returns the fixed versions listed for the given package,
// in record order without duplicates.
func (v Vuln) FixedVersions(ecosystem, name string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range v.Affected {
		if a.Package.Name != name || a.Package.Ecosystem != ecosystem {
			continue
		}
		for _, r := range a.Ranges {
			for _, e := range r.Events {
				if e.Fixed != "" && !seen[e.Fixed] {
					seen[e.Fixed] = true
					out = append(out, e.Fixed)
				}
			}
		}
	}
	return out
}

// GetVuln fetches one record. The id must match ValidID.
func (c *Client) GetVuln(ctx context.Context, id string) (Vuln, error) {
	if !ValidID(id) {
		return Vuln{}, fmt.Errorf("osv: invalid advisory id")
	}
	var v Vuln
	if err := c.do(ctx, http.MethodGet, "/v1/vulns/"+url.PathEscape(id), nil, &v); err != nil {
		return Vuln{}, err
	}
	return v, nil
}

// GetVulns fetches each distinct valid id once. Failures are returned per id;
// a cancelled context aborts with ctx.Err().
func (c *Client) GetVulns(ctx context.Context, ids []string) (map[string]Vuln, map[string]error, error) {
	got := map[string]Vuln{}
	errs := map[string]error{}
	for _, id := range ids {
		if _, ok := got[id]; ok {
			continue
		}
		if _, ok := errs[id]; ok {
			continue
		}
		v, err := c.GetVuln(ctx, id)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, nil, cerr
			}
			errs[id] = err
			continue
		}
		got[id] = v
	}
	return got, errs, nil
}

// do performs one logical request with up to MaxAttempts attempts. Network
// errors, timeouts, 429 and 5xx are retried; other statuses are final.
func (c *Client) do(ctx context.Context, method, path string, body []byte, dst any) error {
	var last *Error
	delay := 500 * time.Millisecond
	for attempt := 1; attempt <= MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		retry, err := c.once(ctx, method, path, body, dst)
		if err == nil {
			return nil
		}
		last = err
		if !retry || attempt == MaxAttempts {
			break
		}
		if serr := c.sleep(ctx, delay); serr != nil {
			return serr
		}
		delay *= 2
	}
	return last
}

func (c *Client) once(parent context.Context, method, path string, body []byte, dst any) (retry bool, _ *Error) {
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return false, &Error{Cause: CauseConnection, Err: err}
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		cause := CauseConnection
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			cause = CauseTimeout
		}
		return true, &Error{Cause: cause, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
			&Error{Cause: CauseOSVError, Status: resp.StatusCode, Err: fmt.Errorf("status %d", resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		cause := CauseConnection
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			cause = CauseTimeout
		}
		return true, &Error{Cause: cause, Err: err}
	}
	if len(data) > MaxResponseBytes {
		return false, &Error{Cause: CauseOSVError, Err: errors.New("response too large")}
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return false, &Error{Cause: CauseOSVError, Err: errors.New("malformed response")}
	}
	return false, nil
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
