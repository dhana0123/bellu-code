package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/credential"
)

// pendingLifetime is how long a state from Start stays valid.
const pendingLifetime = 10 * time.Minute

// Errors of the OAuth flow. Their texts are fixed phrases; they never carry
// tokens, codes, verifiers or response bodies.
var (
	ErrUnknownState = errors.New("oauth: unknown or expired state")
	errOAuthRefresh = errors.New("oauth: token refresh failed")
)

// OAuth runs the OAuth sign-in of remote MCP servers and keeps the tokens in
// the credential store under "mcp:<name>".
type OAuth struct {
	Store *credential.Store
	// HTTP is the client for metadata, registration and token requests. Nil
	// uses http.DefaultClient.
	HTTP *http.Client
	// Now returns the current time. Nil uses time.Now.
	Now func() time.Time
	// Redirect is the redirect URI registered and sent to the server.
	Redirect string

	mu      sync.Mutex
	pending map[string]pendingAuth
}

type pendingAuth struct {
	name, verifier, clientID, tokenURL string
	created                            time.Time
}

type oauthMetadata struct {
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	Registration  string `json:"registration_endpoint"`
}

func credKey(name string) string { return "mcp:" + name }

func (o *OAuth) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o *OAuth) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return http.DefaultClient
}

// challengeS256 returns the PKCE S256 challenge of verifier.
func challengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomB64(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("oauth: random source failed")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newVerifier returns a 64-character base64url string from crypto/rand.
func newVerifier() (string, error) {
	s, err := randomB64(48) // 48 bytes encode to exactly 64 characters
	return s, err
}

func statusErr(what string, code int) error {
	return errors.New("oauth: " + what + " failed (HTTP " + strconv.Itoa(code) + ")")
}

func (o *OAuth) getJSON(ctx context.Context, u string, v any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, errors.New("oauth: invalid server URL")
	}
	resp, err := o.client().Do(req)
	if err != nil {
		return 0, errors.New("oauth: request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v); err != nil {
		return resp.StatusCode, errors.New("oauth: invalid metadata")
	}
	return resp.StatusCode, nil
}

func (o *OAuth) discover(ctx context.Context, origin string) oauthMetadata {
	var md oauthMetadata
	code, err := o.getJSON(ctx, origin+"/.well-known/oauth-authorization-server", &md)
	if err != nil || code != http.StatusOK || md.Authorization == "" || md.Token == "" {
		return oauthMetadata{Authorization: origin + "/authorize", Token: origin + "/token"}
	}
	return md
}

// Start begins a sign-in for the server name at serverURL and returns the
// authorization URL to open in a browser.
func (o *OAuth) Start(name, serverURL string) (string, error) {
	return o.start(context.Background(), name, serverURL)
}

func (o *OAuth) start(ctx context.Context, name, serverURL string) (string, error) {
	u, err := url.Parse(serverURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("oauth: invalid server URL")
	}
	origin := u.Scheme + "://" + u.Host
	md := o.discover(ctx, origin)
	clientID := ""
	if md.Registration != "" {
		id, err := o.register(ctx, md.Registration)
		if err != nil {
			return "", err
		}
		clientID = id
	}
	verifier, err := newVerifier()
	if err != nil {
		return "", err
	}
	state, err := randomB64(32)
	if err != nil {
		return "", err
	}
	au, err := url.Parse(md.Authorization)
	if err != nil {
		return "", errors.New("oauth: invalid authorization endpoint")
	}
	q := au.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", o.Redirect)
	q.Set("state", state)
	q.Set("code_challenge", challengeS256(verifier))
	q.Set("code_challenge_method", "S256")
	au.RawQuery = q.Encode()

	now := o.now()
	o.mu.Lock()
	if o.pending == nil {
		o.pending = map[string]pendingAuth{}
	}
	for k, p := range o.pending {
		if now.Sub(p.created) > pendingLifetime {
			delete(o.pending, k)
		}
	}
	o.pending[state] = pendingAuth{name: name, verifier: verifier, clientID: clientID, tokenURL: md.Token, created: now}
	o.mu.Unlock()
	return au.String(), nil
}

func (o *OAuth) register(ctx context.Context, endpoint string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name":                "Bellu Code",
		"redirect_uris":              []string{o.Redirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", errors.New("oauth: invalid registration endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client().Do(req)
	if err != nil {
		return "", errors.New("oauth: client registration request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", statusErr("client registration", resp.StatusCode)
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.ClientID == "" {
		return "", errors.New("oauth: invalid client registration response")
	}
	return out.ClientID, nil
}

type tokenResponse struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int64  `json:"expires_in"`
}

func (o *OAuth) tokenRequest(ctx context.Context, endpoint string, form url.Values) (tokenResponse, int, error) {
	var tr tokenResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tr, 0, errors.New("oauth: invalid token endpoint")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := o.client().Do(req)
	if err != nil {
		return tr, 0, errors.New("oauth: token request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return tr, resp.StatusCode, statusErr("token request", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr); err != nil || tr.Access == "" {
		return tr, resp.StatusCode, errors.New("oauth: invalid token response")
	}
	return tr, resp.StatusCode, nil
}

func (o *OAuth) expiry(secs int64) int64 {
	if secs <= 0 {
		return 0
	}
	return o.now().Add(time.Duration(secs) * time.Second).UnixMilli()
}

// Callback consumes state (once), exchanges code for tokens and stores them.
// It returns the server name the sign-in was started for.
func (o *OAuth) Callback(ctx context.Context, state, code string) (string, error) {
	o.mu.Lock()
	p, ok := o.pending[state]
	delete(o.pending, state)
	o.mu.Unlock()
	if !ok || o.now().Sub(p.created) > pendingLifetime {
		return "", ErrUnknownState
	}
	tok, _, err := o.tokenRequest(ctx, p.tokenURL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {o.Redirect},
		"client_id":     {p.clientID},
		"code_verifier": {p.verifier},
	})
	if err != nil {
		return "", err
	}
	err = o.Store.Set(credKey(p.name), credential.Credential{
		Type: credential.TypeOAuth, Access: credential.Secret(tok.Access), Refresh: credential.Secret(tok.Refresh),
		Expires:  o.expiry(tok.ExpiresIn),
		Metadata: map[string]string{"client_id": p.clientID, "token_url": p.tokenURL},
	})
	if err != nil {
		return "", errors.New("oauth: storing tokens failed")
	}
	return p.name, nil
}

// Token returns the access token of server name. ok is false when no OAuth
// record exists. An expired token is refreshed first; a failed refresh
// returns an error wrapping errOAuthRefresh.
func (o *OAuth) Token(ctx context.Context, name string) (string, bool, error) {
	if o == nil || o.Store == nil {
		return "", false, nil
	}
	c, ok, err := o.Store.Get(credKey(name))
	if err != nil {
		return "", false, errors.New("oauth: reading tokens failed")
	}
	if !ok || c.Type != credential.TypeOAuth {
		return "", false, nil
	}
	if c.Expires == 0 || o.now().UnixMilli() < c.Expires {
		return c.Access.Reveal(), true, nil
	}
	tokenURL := c.Metadata["token_url"]
	if c.Refresh.Reveal() == "" || tokenURL == "" {
		return "", true, errOAuthRefresh
	}
	tok, _, err := o.tokenRequest(ctx, tokenURL, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {c.Refresh.Reveal()},
		"client_id":     {c.Metadata["client_id"]},
	})
	if err != nil {
		return "", true, errors.Join(errOAuthRefresh, err)
	}
	c.Access = credential.Secret(tok.Access)
	if tok.Refresh != "" {
		c.Refresh = credential.Secret(tok.Refresh)
	}
	c.Expires = o.expiry(tok.ExpiresIn)
	if err := o.Store.Set(credKey(name), c); err != nil {
		return "", true, errors.Join(errOAuthRefresh, errors.New("oauth: storing tokens failed"))
	}
	return c.Access.Reveal(), true, nil
}

// Remove deletes the OAuth record of server name.
func (o *OAuth) Remove(name string) error { return o.Store.Delete(credKey(name)) }

// bearerTransport sets the Authorization header from OAuth.Token. When the
// token cannot be obtained it sets flag so the manager reports auth required.
type bearerTransport struct {
	oauth *OAuth
	name  string
	next  http.RoundTripper
	flag  interface{ Store(bool) }
}

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, ok, err := t.oauth.Token(r.Context(), t.name)
	if err != nil {
		if t.flag != nil {
			t.flag.Store(true)
		}
		return nil, err
	}
	if ok {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	return t.next.RoundTrip(r)
}
