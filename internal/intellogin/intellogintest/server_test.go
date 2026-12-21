package intellogintest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const verifier = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ0123456789"

func post(t *testing.T, s *Server, path string, v url.Values) (int, map[string]any) {
	t.Helper()
	resp, err := http.PostForm(s.URL+path, v)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	m := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m
}

func authorize(t *testing.T, s *Server) url.Values {
	t.Helper()
	sum := sha256.Sum256([]byte(verifier))
	redirect := "http://127.0.0.1:4096" + LoopbackPath
	q := url.Values{"client_id": {ClientID}, "redirect_uri": {redirect}, "response_type": {"code"},
		"state": {"st"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(s.URL + "/oauth/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	u, _ := url.Parse(resp.Header.Get("Location"))
	if !strings.HasPrefix(u.String(), redirect) || u.Query().Get("state") != "st" {
		t.Fatalf("bad location %s", u)
	}
	return u.Query()
}

func codeForm(code string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "client_id": {ClientID}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {"http://127.0.0.1:4096" + LoopbackPath}}
}

func TestCodeRefreshRevoke(t *testing.T) {
	s := New()
	defer s.Close()
	code := authorize(t, s).Get("code")
	st, m := post(t, s, "/oauth/token", codeForm(code))
	if st != 200 || m["bskg_api_key"] == "" || m["account"] == nil || m["refresh_token"] == nil {
		t.Fatalf("%d %v", st, m)
	}
	if st, _ := post(t, s, "/oauth/token", codeForm(code)); st != 400 {
		t.Fatal("code reuse should fail")
	}
	// reuse revoked the grant
	rt := m["refresh_token"].(string)
	if st, m := post(t, s, "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {ClientID}, "refresh_token": {rt}}); st != 400 || m["error"] != "invalid_grant" {
		t.Fatalf("%d %v", st, m)
	}
}

func TestRefreshRotation(t *testing.T) {
	s := New()
	defer s.Close()
	_, m := post(t, s, "/oauth/token", codeForm(authorize(t, s).Get("code")))
	rt := m["refresh_token"].(string)
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {ClientID}, "refresh_token": {rt}}
	st, m2 := post(t, s, "/oauth/token", form)
	if st != 200 || m2["refresh_token"] == rt || m2["bskg_api_key"] != nil {
		t.Fatalf("%d %v", st, m2)
	}
	if st, _ := post(t, s, "/oauth/token", form); st != 400 {
		t.Fatal("reuse should fail")
	}
	form.Set("refresh_token", m2["refresh_token"].(string))
	if st, _ := post(t, s, "/oauth/token", form); st != 400 {
		t.Fatal("grant should be revoked after reuse")
	}
}

func TestDeviceFlow(t *testing.T) {
	s := New()
	defer s.Close()
	_, d := post(t, s, "/oauth/device", url.Values{"client_id": {ClientID}})
	poll := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {ClientID}, "device_code": {d["device_code"].(string)}}
	if _, m := post(t, s, "/oauth/token", poll); m["error"] != "authorization_pending" {
		t.Fatalf("%v", m)
	}
	s.SlowDownNext(1)
	if _, m := post(t, s, "/oauth/token", poll); m["error"] != "slow_down" {
		t.Fatalf("%v", m)
	}
	s.ApproveDevice()
	if st, m := post(t, s, "/oauth/token", poll); st != 200 || m["access_token"] == nil {
		t.Fatalf("%d %v", st, m)
	}
	s.DenyDevice()
	if _, m := post(t, s, "/oauth/token", poll); m["error"] != "access_denied" {
		t.Fatalf("%v", m)
	}
	s.ExpireDevice()
	if _, m := post(t, s, "/oauth/token", poll); m["error"] != "expired_token" {
		t.Fatalf("%v", m)
	}
}

func TestSwitches(t *testing.T) {
	s := New()
	defer s.Close()
	_, m := post(t, s, "/oauth/token", codeForm(authorize(t, s).Get("code")))
	at := m["access_token"].(string)
	s.FailRevoke(503)
	if st, _ := post(t, s, "/oauth/revoke", url.Values{"token": {at}}); st != 503 {
		t.Fatal("want 503")
	}
	s.FailRevoke(0)
	if st, _ := post(t, s, "/oauth/revoke", url.Values{"token": {at}}); st != 200 {
		t.Fatal("want 200")
	}
	if r := s.Revoked(); len(r) != 1 || r[0] != at {
		t.Fatalf("%v", r)
	}
	s.FailToken(500)
	if st, _ := post(t, s, "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {ClientID}}); st != 500 {
		t.Fatal("want 500")
	}
	s.FailToken(0)
	s.DenyAuthorize(true)
	if e := authorize(t, s).Get("error"); e != "access_denied" {
		t.Fatalf("%q", e)
	}
	s.SetDelay(50 * time.Millisecond)
	start := time.Now()
	post(t, s, "/oauth/revoke", url.Values{"token": {"x"}})
	if time.Since(start) < 50*time.Millisecond {
		t.Fatal("delay not applied")
	}
}

func TestAuthorizeValidation(t *testing.T) {
	s := New()
	defer s.Close()
	resp, _ := http.Get(s.URL + "/oauth/authorize?client_id=bellu-code&redirect_uri=http://evil.example/cb")
	if resp.StatusCode != 400 {
		t.Fatalf("%d", resp.StatusCode)
	}
	resp.Body.Close()
}
