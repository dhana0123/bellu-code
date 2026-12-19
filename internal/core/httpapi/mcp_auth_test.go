package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
)

// lastVerifier is the code_verifier the last token request carried.
var lastVerifier string

// authEnv is an mcpEnv with a remote server "r" declared in config and an
// OAuth server that issues the fixed tokens below.
func authEnv(t *testing.T) (*env, *mcp.OAuth) {
	t.Helper()
	lastVerifier = ""
	e, _ := mcpEnv(t, okServer(t))
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			lastVerifier = r.PostForm.Get("code_verifier")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "ACCESS-SECRET", "refresh_token": "REFRESH-SECRET", "expires_in": 3600})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(idp.Close)
	o := &mcp.OAuth{Store: e.core.d.Credentials, HTTP: idp.Client(), Redirect: "http://127.0.0.1:1/api/mcp/auth/callback"}
	e.core.d.OAuth = o
	body := `{"name":"r","server":{"type":"remote","url":"` + idp.URL + `/mcp"}}`
	if rec := e.do("POST", "/api/mcp", body); rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/mcp", `{"name":"l","server":`+localDef+`}`); rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return e, o
}

func startAuth(t *testing.T, e *env) (authURL *url.URL, body string) {
	t.Helper()
	rec := e.do("POST", "/api/mcp/r/auth", "")
	if rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(decode[McpAuthStart](t, rec).URL)
	if err != nil {
		t.Fatal(err)
	}
	return u, rec.Body.String()
}

func TestMCPAuthStartChallenge(t *testing.T) {
	e, o := authEnv(t)
	u, body := startAuth(t, e)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("code_challenge") == "" {
		t.Fatalf("url = %s", u)
	}
	if q.Get("redirect_uri") != o.Redirect {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	// Complete the exchange to learn the verifier the server kept.
	rec := e.do("GET", "/api/mcp/auth/callback?state="+url.QueryEscape(q.Get("state"))+"&code=c", "")
	if rec.Code != 200 {
		t.Fatalf("callback: %d", rec.Code)
	}
	sum := sha256.Sum256([]byte(lastVerifier))
	if lastVerifier == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		t.Fatalf("challenge does not match verifier %q", lastVerifier)
	}
	if strings.Contains(body, lastVerifier) || strings.Contains(rec.Body.String(), lastVerifier) {
		t.Fatal("a response leaks the verifier")
	}
}

func TestMCPAuthStartErrors(t *testing.T) {
	e, _ := authEnv(t)
	if rec := e.do("POST", "/api/mcp/nope/auth", ""); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/mcp/l/auth", ""); rec.Code != 400 {
		t.Fatalf("local: %d %s", rec.Code, rec.Body)
	}
}

func TestMCPAuthCallback(t *testing.T) {
	e, o := authEnv(t)
	u, _ := startAuth(t, e)
	state := u.Query().Get("state")

	rec := e.do("GET", "/api/mcp/auth/callback?state=bogus&code=CODE-SECRET", "")
	if rec.Code != 400 || strings.Contains(rec.Body.String(), "CODE-SECRET") {
		t.Fatalf("unknown state: %d %s", rec.Code, rec.Body)
	}
	rec = e.do("GET", "/api/mcp/auth/callback?state="+url.QueryEscape(state)+"&code=CODE-SECRET", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != mcpAuthDone {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	if tok, ok, err := o.Token(t.Context(), "r"); err != nil || !ok || tok != "ACCESS-SECRET" {
		t.Fatalf("stored token ok=%v err=%v", ok, err)
	}
	// The state is single use.
	rec = e.do("GET", "/api/mcp/auth/callback?state="+url.QueryEscape(state)+"&code=CODE-SECRET", "")
	if rec.Code != 400 {
		t.Fatalf("reuse: %d", rec.Code)
	}
	for _, s := range []string{"ACCESS-SECRET", "REFRESH-SECRET", "CODE-SECRET", state} {
		if strings.Contains(rec.Body.String(), s) {
			t.Fatalf("body leaks %q", s)
		}
	}
}

func TestMCPAuthCallbackExpiredState(t *testing.T) {
	e, o := authEnv(t)
	now := time.Now()
	o.Now = func() time.Time { return now }
	u, _ := startAuth(t, e)
	now = now.Add(11 * time.Minute)
	rec := e.do("GET", "/api/mcp/auth/callback?state="+url.QueryEscape(u.Query().Get("state"))+"&code=c", "")
	if rec.Code != 400 {
		t.Fatalf("expired: %d", rec.Code)
	}
}

func TestMCPAuthRemove(t *testing.T) {
	e, _ := authEnv(t)
	if err := e.core.d.Credentials.Set("mcp:r", credential.Credential{Type: "oauth", Access: "ACCESS-SECRET"}); err != nil {
		t.Fatal(err)
	}
	if rec := e.do("DELETE", "/api/mcp/nope/auth", ""); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	rec := e.do("DELETE", "/api/mcp/r/auth", "")
	if rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if _, ok, _ := e.core.d.Credentials.Get("mcp:r"); ok {
		t.Fatal("credential still stored")
	}
	list := e.do("GET", "/api/mcp", "")
	if !strings.Contains(list.Body.String(), `"auth":"required"`) || strings.Contains(list.Body.String(), "ACCESS-SECRET") {
		t.Fatalf("list: %s", list.Body)
	}
}
