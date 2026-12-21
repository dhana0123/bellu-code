package intellogin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func jsonReply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// Feature: bellu-intel-login, Property 2: PKCE round trip (client side)
// **Validates: Requirements 10.1**
func TestPKCEGenerators(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := NewVerifier()
		if err != nil {
			t.Fatal(err)
		}
		if len(v) < 43 || len(v) > 128 || strings.ContainsAny(v, "+/=") {
			t.Fatalf("bad verifier %q", v)
		}
		ch := ChallengeS256(v)
		if len(ch) != 43 {
			t.Fatalf("challenge length %d", len(ch))
		}
	})
	// RFC 7636 appendix B vector.
	got := ChallengeS256("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("challenge %s", got)
	}
	a, _ := NewState()
	b, _ := NewState()
	if a == b || len(a) < 8 {
		t.Fatal("state not random")
	}
}

func TestAuthorizeURL(t *testing.T) {
	c, _ := NewClient("https://intel.example/", nil)
	u, err := c.AuthorizeURL("http://127.0.0.1:1234/api/intel/callback", "chal", "state123", "my box")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := url.Parse(u)
	q := p.Query()
	if p.Host != "intel.example" || p.Path != "/oauth/authorize" ||
		q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" ||
		q.Get("client_id") != "bellu-code" || q.Get("state") != "state123" ||
		q.Get("device_name") != "my box" || q.Get("code_challenge") != "chal" ||
		q.Get("redirect_uri") != "http://127.0.0.1:1234/api/intel/callback" {
		t.Fatalf("bad url %s", u)
	}
	for _, n := range []string{"", "  ", "a\nb", strings.Repeat("x", 65)} {
		if _, err := c.AuthorizeURL("r", "c", "s", n); !errors.Is(err, ErrInvalidDeviceName) {
			t.Fatalf("name %q: %v", n, err)
		}
	}
}

func TestExchangeCode(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/oauth/token" || r.Method != "POST" ||
			r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
			r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "c1" ||
			r.PostForm.Get("code_verifier") != "v1" || r.PostForm.Get("client_id") != "bellu-code" ||
			r.PostForm.Get("redirect_uri") != "http://127.0.0.1:9/api/intel/callback" {
			jsonReply(w, 400, `{"error":"invalid_request"}`)
			return
		}
		jsonReply(w, 200, `{"access_token":"a","refresh_token":"r","token_type":"Bearer","expires_in":900,
			"account":{"email":"a@b.c","name":"A"}}`)
	})
	tk, err := c.ExchangeCode(context.Background(), "c1", "v1", "http://127.0.0.1:9/api/intel/callback")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Account.Email != "a@b.c" ||
		tk.RefreshToken != "r" || tk.AccessToken != "a" || tk.ExpiresIn != 900 {
		t.Fatalf("%+v", tk)
	}
}

func TestDeviceFlow(t *testing.T) {
	polls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/oauth/device":
			if r.PostForm.Get("client_id") != "bellu-code" || r.PostForm.Get("device_name") != "dev" {
				jsonReply(w, 400, `{"error":"invalid_client"}`)
				return
			}
			jsonReply(w, 200, `{"device_code":"dc","user_code":"ABCD-EFGH","verification_uri":"https://i/device",
				"verification_uri_complete":"https://i/device?code=ABCD-EFGH","expires_in":600,"interval":5}`)
		case "/oauth/token":
			if r.PostForm.Get("grant_type") != DeviceGrantType || r.PostForm.Get("device_code") != "dc" {
				jsonReply(w, 400, `{"error":"invalid_grant"}`)
				return
			}
			polls++
			switch polls {
			case 1:
				jsonReply(w, 400, `{"error":"authorization_pending"}`)
			case 2:
				jsonReply(w, 400, `{"error":"slow_down"}`)
			default:
				jsonReply(w, 200, `{"access_token":"a","refresh_token":"r"}`)
			}
		}
	})
	ctx := context.Background()
	d, err := c.DeviceStart(ctx, "dev")
	if err != nil || d.DeviceCode != "dc" || d.UserCode != "ABCD-EFGH" || d.Interval != 5 || d.ExpiresIn != 600 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := c.DeviceToken(ctx, "dc"); !errors.Is(err, ErrAuthorizationPending) {
		t.Fatal(err)
	}
	if _, err := c.DeviceToken(ctx, "dc"); !errors.Is(err, ErrSlowDown) {
		t.Fatal(err)
	}
	tk, err := c.DeviceToken(ctx, "dc")
	if err != nil || tk.AccessToken != "a" {
		t.Fatalf("%+v %v", tk, err)
	}
}

func TestRefreshAndRevoke(t *testing.T) {
	var revoked url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/oauth/token":
			if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "old" {
				jsonReply(w, 400, `{"error":"invalid_grant"}`)
				return
			}
			jsonReply(w, 200, `{"access_token":"a2","refresh_token":"r2","token_type":"Bearer","expires_in":900}`)
		case "/oauth/revoke":
			revoked = r.PostForm
			w.WriteHeader(200)
		}
	})
	ctx := context.Background()
	tk, err := c.Refresh(ctx, "old")
	if err != nil || tk.RefreshToken != "r2" || tk.AccessToken != "a2" {
		t.Fatalf("%+v %v", tk, err)
	}
	if _, err := c.Refresh(ctx, "reused"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatal(err)
	}
	if err := c.Revoke(ctx, "tok"); err != nil || revoked.Get("token") != "tok" || revoked.Get("client_id") != "bellu-code" {
		t.Fatalf("%v %v", err, revoked)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := map[string]error{
		"access_denied": ErrAccessDenied, "expired_token": ErrExpiredToken, "invalid_grant": ErrInvalidGrant,
		"authorization_pending": ErrAuthorizationPending, "slow_down": ErrSlowDown,
	}
	for code, want := range cases {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			jsonReply(w, 400, `{"error":"`+code+`"}`)
		})
		if _, err := c.DeviceToken(context.Background(), "dc"); !errors.Is(err, want) {
			t.Fatalf("%s: %v", code, err)
		}
	}
}

func TestErrorsCarryNoBody(t *testing.T) {
	const secret = "SECRET-BODY-TEXT"
	for _, status := range []int{400, 401, 500, 502} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			jsonReply(w, status, `{"error":"`+secret+`","error_description":"`+secret+`"}`)
		})
		_, err := c.ExchangeCode(context.Background(), "code-xyz", "verifier-xyz", "http://127.0.0.1:1/x")
		if err == nil {
			t.Fatal("want error")
		}
		for _, s := range []string{secret, "code-xyz", "verifier-xyz"} {
			if strings.Contains(err.Error(), s) {
				t.Fatalf("error leaks %q: %v", s, err)
			}
		}
	}
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 500, secret) })
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrServer) {
		t.Fatal(err)
	}
}

func TestNoRedirects(t *testing.T) {
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer target.Close()
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrRedirect) {
		t.Fatal(err)
	}
	if hit {
		t.Fatal("redirect followed")
	}
}

func TestBodyCap(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"access_token":"` + strings.Repeat("a", maxBodyBytes+10) + `"}`))
	})
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrBadResponse) {
		t.Fatal(err)
	}
}

func TestTimeoutAndUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, &http.Client{Timeout: 50 * time.Millisecond})
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	u := dead.URL
	dead.Close()
	c2, _ := NewClient(u, nil)
	if err := c2.Revoke(context.Background(), "x"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestBadResponses(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 200, `not json`) })
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrBadResponse) {
		t.Fatal(err)
	}
	c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 200, `{}`) })
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, ErrBadResponse) {
		t.Fatal(err)
	}
	if _, err := NewClient("ftp://x", nil); err == nil {
		t.Fatal("want invalid url")
	}
}
