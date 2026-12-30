package api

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

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// maxErrorBody bounds how much of a non-2xx answer is read.
const maxErrorBody = 64 << 10

// APIError is a non-2xx answer of the Core. Code and Message come from the
// Core's error body; when the body is not one, Message holds the trimmed body
// text or the HTTP status text. It never contains request credentials.
type APIError struct {
	Status  int
	Code    string
	Message string
	// Method and Path name the request that failed: the route template, so
	// they hold no id and no credential (Requirement 21.137).
	Method, Path string
}

func (e *APIError) Error() string {
	switch {
	case e.Code != "" && e.Message != "":
		return fmt.Sprintf("%s (%s, HTTP %d)", e.Message, e.Code, e.Status)
	case e.Message != "":
		return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

// IsUnauthorized reports whether err is a 401 answer.
func IsUnauthorized(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusUnauthorized
}

// IsNotFound reports whether err is a 404 answer.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// transportError is a failure before an answer arrived. Its text has the
// credential removed and carries no request URL.
type transportError struct {
	msg   string
	cause error
	// method and path name the request, as APIError does.
	method, path string
}

func (e *transportError) Error() string { return e.msg }
func (e *transportError) Unwrap() error { return e.cause }

// Client is the REST client of the Core. It is safe for concurrent use.
type Client struct {
	base     *url.URL
	http     *http.Client // no overall timeout; per-request contexts bound each call
	user     string
	password string
}

// Option configures New.
type Option func(*Client)

// WithHTTPClient replaces the HTTP client, for tests and custom transports.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// New returns a client for the Core at baseURL (for example
// "http://127.0.0.1:4096"). The credential is sent as HTTP Basic auth in a
// request header; when password is empty no header is sent. A base URL that
// carries user info is rejected so the credential has one place only.
func New(baseURL, username, password string, opts ...Option) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("api: the Core address must be an http or https URL with a host")
	}
	if u.User != nil {
		return nil, errors.New("api: the Core address must not contain credentials")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery, u.Fragment = "", ""
	c := &Client{base: u, http: &http.Client{}, user: username, password: password}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// route is one Core endpoint: method and a path template with {name} segments.
type route struct{ method, tmpl string }

// expand fills the {name} segments of the template with the escaped values, in
// order.
func (r route) expand(vals ...string) string {
	var b strings.Builder
	rest, i := r.tmpl, 0
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:open])
		end := strings.IndexByte(rest[open:], '}')
		if end < 0 || i >= len(vals) {
			panic("api: route " + r.tmpl + " expanded with the wrong number of values")
		}
		b.WriteString(url.PathEscape(vals[i]))
		i++
		rest = rest[open+end+1:]
	}
	if i != len(vals) {
		panic("api: route " + r.tmpl + " expanded with the wrong number of values")
	}
	return b.String()
}

// setAuth attaches the Basic credential as a request header.
func (c *Client) setAuth(req *http.Request) {
	if c.password != "" {
		req.SetBasicAuth(c.user, c.password)
	}
}

// scrub removes the credential from s.
func (c *Client) scrub(s string) string {
	if c.password != "" {
		s = strings.ReplaceAll(s, c.password, "[redacted]")
	}
	return s
}

func (c *Client) endpoint(path string, q url.Values) string {
	// path is already escaped; joining as text keeps %2F in an id intact.
	s := c.base.String() + path
	if len(q) > 0 {
		s += "?" + q.Encode()
	}
	return s
}

// call sends one request. A non-nil in is sent as a JSON body; a non-nil out
// receives the JSON answer. Any 2xx status succeeds.
func (c *Client) call(ctx context.Context, r route, vals []string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("api: encode request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, c.endpoint(r.expand(vals...), q), body)
	if err != nil {
		return &transportError{msg: "api: build request: " + c.scrub(errText(err)), cause: nil}
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.setAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return c.transport(r, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		ae := decodeAPIError(resp)
		ae.Method, ae.Path = r.method, r.tmpl
		return ae
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &transportError{msg: "api: " + r.method + " " + r.tmpl + ": decode answer: " + c.scrub(errText(err)), cause: err, method: r.method, path: r.tmpl}
	}
	return nil
}

// transport maps an http.Client failure to an error without the request URL.
func (c *Client) transport(r route, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	cause := err
	var ue *url.Error
	if errors.As(err, &ue) {
		cause = ue.Err
	}
	return &transportError{msg: "api: " + r.method + " " + r.tmpl + ": " + c.scrub(errText(cause)), cause: cause, method: r.method, path: r.tmpl}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func decodeAPIError(resp *http.Response) *APIError {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	ae := &APIError{Status: resp.StatusCode}
	var eb wire.ErrorBody
	if json.Unmarshal(raw, &eb) == nil && (eb.Error.Code != "" || eb.Error.Message != "") {
		ae.Code, ae.Message = eb.Error.Code, eb.Error.Message
		return ae
	}
	if t := strings.TrimSpace(string(raw)); t != "" {
		ae.Message = t
	} else {
		ae.Message = http.StatusText(resp.StatusCode)
	}
	return ae
}
