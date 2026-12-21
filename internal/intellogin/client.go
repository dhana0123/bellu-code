// Package intellogin implements the Bellu Intel OAuth client and login flows.
package intellogin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// ClientID is the public OAuth client id registered at Intel.
	ClientID = "bellu-code"
	// CallbackPath is the fixed loopback redirect path.
	CallbackPath = "/api/intel/callback"
	// DeviceGrantType is the RFC 8628 grant_type value.
	DeviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

	requestTimeout = 10 * time.Second
	maxBodyBytes   = 1 << 20
	maxDeviceName  = 64
)

// Typed errors. Each carries a cause label only, never a response body,
// token, code or URL.
var (
	ErrAuthorizationPending = errors.New("intel: authorization_pending")
	ErrSlowDown             = errors.New("intel: slow_down")
	ErrAccessDenied         = errors.New("intel: access_denied")
	ErrExpiredToken         = errors.New("intel: expired_token")
	ErrInvalidGrant         = errors.New("intel: invalid_grant")
	ErrInvalidRequest       = errors.New("intel: invalid_request")
	ErrUnreachable          = errors.New("intel: unreachable")
	ErrTimeout              = errors.New("intel: timeout")
	ErrBadResponse          = errors.New("intel: bad_response")
	ErrRedirect             = errors.New("intel: unexpected_redirect")
	ErrServer               = errors.New("intel: server_error")
	ErrInvalidDeviceName    = errors.New("intel: invalid_device_name")
)

// Account is the Intel account attached to a first-issue token response.
type Account struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// Tokens is the token endpoint response. Account is set only on first issue (authorization_code and device_code grants).
type Tokens struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	TokenType    string  `json:"token_type"`
	ExpiresIn    int     `json:"expires_in"`
	Account      Account `json:"account"`
}

// DeviceAuth is the RFC 8628 device authorization response.
type DeviceAuth struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// Client talks to the Intel server. It never follows redirects.
type Client struct {
	base string
	http *http.Client
}

// NewClient returns a Client for the Intel base URL. A nil hc uses a client
// with the default 10 s timeout. Redirect following is always disabled.
func NewClient(baseURL string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("intel: invalid_url")
	}
	c := &http.Client{Timeout: requestTimeout}
	if hc != nil {
		cp := *hc
		if cp.Timeout == 0 {
			cp.Timeout = requestTimeout
		}
		c = &cp
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: u.String(), http: c}, nil
}

// AuthorizeURL builds the browser authorization URL with an S256 challenge.
func (c *Client) AuthorizeURL(redirectURI, challenge, state, deviceName string) (string, error) {
	if !validDeviceName(deviceName) {
		return "", ErrInvalidDeviceName
	}
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {ClientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"device_name":           {deviceName},
	}
	return c.base + "/oauth/authorize?" + q.Encode(), nil
}

// ExchangeCode redeems an authorization code.
func (c *Client) ExchangeCode(ctx context.Context, code, verifier, redirectURI string) (Tokens, error) {
	return c.token(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {redirectURI},
	})
}

// DeviceStart begins a device authorization.
func (c *Client) DeviceStart(ctx context.Context, deviceName string) (DeviceAuth, error) {
	var d DeviceAuth
	if !validDeviceName(deviceName) {
		return d, ErrInvalidDeviceName
	}
	err := c.post(ctx, "/oauth/device", url.Values{"client_id": {ClientID}, "device_name": {deviceName}}, &d)
	if err == nil && (d.DeviceCode == "" || d.UserCode == "" || d.VerificationURI == "") {
		return DeviceAuth{}, ErrBadResponse
	}
	return d, err
}

// DeviceToken polls once for the result of a device authorization. Pending
// and slow-down answers are returned as ErrAuthorizationPending and ErrSlowDown.
func (c *Client) DeviceToken(ctx context.Context, deviceCode string) (Tokens, error) {
	return c.token(ctx, url.Values{"grant_type": {DeviceGrantType}, "device_code": {deviceCode}})
}

// Refresh rotates a refresh token. The response has no account.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	return c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

// Revoke revokes a token (RFC 7009). Unknown tokens succeed.
func (c *Client) Revoke(ctx context.Context, token string) error {
	return c.post(ctx, "/oauth/revoke", url.Values{"token": {token}, "client_id": {ClientID}}, nil)
}

func (c *Client) token(ctx context.Context, form url.Values) (Tokens, error) {
	form.Set("client_id", ClientID)
	var t Tokens
	if err := c.post(ctx, "/oauth/token", form, &t); err != nil {
		return Tokens{}, err
	}
	if t.AccessToken == "" || t.RefreshToken == "" {
		return Tokens{}, ErrBadResponse
	}
	return t, nil
}

// post sends a form POST. A 2xx body is decoded into out when out is non-nil.
func (c *Client) post(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return ErrInvalidRequest
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return transportCause(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return transportCause(err)
	}
	if len(body) > maxBodyBytes {
		return ErrBadResponse
	}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return ErrRedirect
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if out == nil {
			return nil
		}
		if json.Unmarshal(body, out) != nil {
			return ErrBadResponse
		}
		return nil
	}
	return oauthCause(resp.StatusCode, body)
}

func transportCause(err error) error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return ErrTimeout
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return ErrUnreachable
}

// oauthCause maps an RFC 6749 error body to a typed error. Unknown codes and
// unparsable bodies collapse to a generic cause; the text is never kept.
func oauthCause(status int, body []byte) error {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	switch e.Error {
	case "authorization_pending":
		return ErrAuthorizationPending
	case "slow_down":
		return ErrSlowDown
	case "access_denied":
		return ErrAccessDenied
	case "expired_token":
		return ErrExpiredToken
	case "invalid_grant":
		return ErrInvalidGrant
	case "invalid_request", "invalid_client", "unauthorized_client", "unsupported_grant_type":
		return ErrInvalidRequest
	}
	if status >= 500 {
		return ErrServer
	}
	return ErrBadResponse
}

// validDeviceName mirrors the Intel rule: 1 to 64 printable characters.
func validDeviceName(n string) bool {
	if !utf8.ValidString(n) || utf8.RuneCountInString(n) > maxDeviceName || strings.TrimSpace(n) == "" {
		return false
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// NewVerifier returns a PKCE code verifier of 43 unreserved characters.
func NewVerifier() (string, error) { return randomToken(32) }

// NewState returns an unguessable state value (43 characters).
func NewState() (string, error) { return randomToken(32) }

// ChallengeS256 returns the S256 challenge for a verifier.
func ChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
