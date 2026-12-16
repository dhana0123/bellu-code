package server

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/server/routes"
	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 27: Authentication and bind rules
// **Validates: Requirements 12.5, 12.7**

type credVariant struct {
	name  string
	valid bool
}

var credVariants = []credVariant{
	{"none", false},
	{"wrong-password", false},
	{"right-password", true},
	{"expired-token", false},
	{"forged-token", false},
	{"valid-token", true},
	{"valid-cookie", true},
	{"forged-cookie", false},
	{"expired-cookie", false},
	{"query-right-password", true},
	{"query-wrong-password", false},
}

func applyCred(r *http.Request, name, pw string, a auth.Authenticator) {
	valid, _ := a.IssueSession(time.Now())
	expired, _ := a.IssueSession(time.Now().Add(-auth.SessionTTL - time.Hour))
	forged := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10) + "." + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	cookie := func(v string) { r.AddCookie(&http.Cookie{Name: auth.SessionCookieName(r.Host), Value: v}) }
	switch name {
	case "wrong-password":
		r.SetBasicAuth(auth.Username, pw+"x")
	case "right-password":
		r.SetBasicAuth(auth.Username, pw)
	case "expired-token":
		r.SetBasicAuth(auth.Username, expired)
	case "forged-token":
		r.SetBasicAuth(auth.Username, forged)
	case "valid-token":
		r.SetBasicAuth(auth.Username, valid)
	case "valid-cookie":
		cookie(valid)
	case "forged-cookie":
		cookie(forged)
	case "expired-cookie":
		cookie(expired)
	case "query-right-password":
		q := r.URL.Query()
		q.Set("auth_token", base64.StdEncoding.EncodeToString([]byte(auth.Username+":"+pw)))
		r.URL.RawQuery = q.Encode()
	case "query-wrong-password":
		q := r.URL.Query()
		q.Set("auth_token", base64.StdEncoding.EncodeToString([]byte(auth.Username+":"+pw+"x")))
		r.URL.RawQuery = q.Encode()
	}
}

func TestPropertyAuthGuardsEveryNonPublicRoute(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pw := rapid.StringN(1, 30, -1).Draw(t, "password")
		port := rapid.IntRange(1024, 65535).Draw(t, "port")
		seg := rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "segment")
		v := rapid.SampledFrom(credVariants).Draw(t, "credential")

		ran := 0
		goH := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { ran++ })
		tbl, err := routes.NewTable([]routes.Route{
			{Method: "GET", Pattern: "/api/" + seg, Group: "g", Owner: routes.OwnerGo},
			{Method: "GET", Pattern: "/auth/*", Group: "a", Owner: routes.OwnerGo, Public: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		a := auth.New(pw)
		s := &Server{Table: tbl, Auth: a, Go: goH, Proxy: goH, StrictAPI: true}

		r := httptest.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/api/"+seg, nil)
		applyCred(r, v.name, pw, a)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)

		if v.valid {
			if ran != 1 || w.Code != 200 {
				t.Fatalf("%s: route should run (ran=%d code=%d)", v.name, ran, w.Code)
			}
		} else if ran != 0 || w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: route must not run (ran=%d code=%d)", v.name, ran, w.Code)
		}

		// Public routes run regardless of credentials.
		ran = 0
		pr := httptest.NewRequest("GET", "/auth/login", nil)
		applyCred(pr, v.name, pw, a)
		s.ServeHTTP(httptest.NewRecorder(), pr)
		if ran != 1 {
			t.Fatalf("public route did not run for %s", v.name)
		}
	})
}
