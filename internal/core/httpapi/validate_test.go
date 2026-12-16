package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/google/jsonschema-go/jsonschema"
)

type testReq struct {
	Title string `json:"title"`
	Count int    `json:"count"`
}

type testQuery struct {
	Limit int `json:"limit,omitempty"`
}

func testOps() []contract.Op {
	return []contract.Op{{
		ID: "test.create", Method: "POST", Path: "/api/test",
		Request: testReq{}, Query: testQuery{},
		Response: map[int]any{201: testReq{}}, Errors: []int{400},
		Refine: func(req, _ *jsonschema.Schema) {
			t := req.Properties["title"]
			one, max := 1, 5
			t.MinLength, t.MaxLength = &one, &max
		},
	}}
}

func do(t *testing.T, ran *bool, target, body string) (*httptest.ResponseRecorder, ErrorBody) {
	t.Helper()
	mux := http.NewServeMux()
	err := Mount(mux, testOps(), map[string]Handler{"test.create": func(w http.ResponseWriter, r *http.Request) error {
		*ran = true
		w.WriteHeader(201)
		return nil
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", target, strings.NewReader(body)))
	var eb ErrorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &eb)
	return rec, eb
}

func TestValidRequestReachesHandler(t *testing.T) {
	var ran bool
	rec, _ := do(t, &ran, "/api/test?limit=3", `{"title":"ok","count":1}`)
	if rec.Code != 201 || !ran {
		t.Fatalf("code=%d ran=%v", rec.Code, ran)
	}
}

func TestEveryFailingPathListed(t *testing.T) {
	var ran bool
	rec, eb := do(t, &ran, "/api/test?limit=abc&x=1", `{"title":"toolong!","count":"n","extra":1}`)
	if rec.Code != 400 || ran || eb.Error.Code != CodeValidationFailed {
		t.Fatalf("code=%d ran=%v body=%s", rec.Code, ran, rec.Body)
	}
	got := map[string]string{}
	for _, f := range eb.Error.Fields {
		got[f.Path] = f.Reason
	}
	want := map[string]string{
		"body.title": "too_long", "body.count": "wrong_type", "body.extra": "unknown_field",
		"query.limit": "wrong_type", "query.x": "unknown_field",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for p, r := range want {
		if got[p] != r {
			t.Errorf("%s: got %q want %q", p, got[p], r)
		}
	}
}

func TestMissingAndMalformedBody(t *testing.T) {
	var ran bool
	_, eb := do(t, &ran, "/api/test", `{}`)
	if len(eb.Error.Fields) != 2 || ran {
		t.Fatalf("%+v", eb)
	}
	_, eb = do(t, &ran, "/api/test", `{`)
	if eb.Error.Fields[0].Reason != "invalid_json" {
		t.Fatalf("%+v", eb)
	}
}

func TestMountRejectsUndeclaredAndMissingHandlers(t *testing.T) {
	err := Mount(http.NewServeMux(), testOps(), map[string]Handler{"other": nil}, nil)
	if err == nil || !strings.Contains(err.Error(), "no handler") {
		t.Fatalf("%v", err)
	}
	h := func(http.ResponseWriter, *http.Request) error { return nil }
	err = Mount(http.NewServeMux(), testOps(), map[string]Handler{"test.create": h, "ghost": h}, nil)
	if err == nil || !strings.Contains(err.Error(), "no declaration") {
		t.Fatalf("%v", err)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{session.ErrNotFound, 404, CodeNotFound},
		{session.ErrInvalidTitle, 400, CodeValidationFailed},
		{session.ErrStorage, 500, CodeStorageFailed},
		{ErrUnauthorized, 401, CodeUnauthorized},
		{ErrUnavailable, 503, CodeUnavailable},
		{errors.New("boom"), 500, CodeStorageFailed},
	}
	for _, c := range cases {
		s, b := Classify(c.err)
		if s != c.status || b.Error.Code != c.code {
			t.Errorf("%v: got %d %s", c.err, s, b.Error.Code)
		}
	}
}
