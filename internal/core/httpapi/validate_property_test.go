package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/google/jsonschema-go/jsonschema"
	"pgregory.net/rapid"
)

type propReq struct {
	Title string   `json:"title"`
	Count int      `json:"count"`
	Kind  string   `json:"kind"`
	Tags  []string `json:"tags,omitempty"`
}

type propQuery struct {
	Limit int `json:"limit,omitempty"`
}

func propOps() []contract.Op {
	return []contract.Op{{
		ID: "prop.create", Method: "POST", Path: "/api/prop",
		Request: propReq{}, Query: propQuery{},
		Response: map[int]any{201: propReq{}}, Errors: []int{400},
		Refine: func(req, q *jsonschema.Schema) {
			one, five := 1, 5
			req.Properties["title"].MinLength, req.Properties["title"].MaxLength = &one, &five
			zero, ten, onef, fifty := 0.0, 10.0, 1.0, 50.0
			req.Properties["count"].Minimum, req.Properties["count"].Maximum = &zero, &ten
			req.Properties["kind"].Enum = []any{"a", "b", "c"}
			q.Properties["limit"].Minimum, q.Properties["limit"].Maximum = &onef, &fifty
		},
	}}
}

// violation names one way to break a field. A nil value with missing=true
// removes the field.
type violation struct {
	missing bool
	value   any
}

// bodyViolations lists the ways each body field can be broken.
var bodyViolations = map[string][]violation{
	"title": {{missing: true}, {value: 7}, {value: ""}, {value: "toolong"}},
	"count": {{missing: true}, {value: "x"}, {value: -1}, {value: 11}},
	"kind":  {{missing: true}, {value: true}, {value: "zzz"}},
	"tags":  {{value: "notalist"}, {value: []any{1}}},
}

// queryViolations are raw limit values that fail validation.
var queryViolations = []string{"abc", "0", "51", "-3"}

// Feature: bellu-code-clean-rebuild, Property 7: Invalid requests are rejected whole
// **Validates: Requirements 5.7, 8.7**
func TestProperty_InvalidRequestsRejectedWhole(t *testing.T) {
	names := []string{"title", "count", "kind", "tags", "limit"}
	rapid.Check(t, func(rt *rapid.T) {
		body := map[string]any{
			"title": rapid.StringMatching(`[a-z]{1,5}`).Draw(rt, "title"),
			"count": rapid.IntRange(0, 10).Draw(rt, "count"),
			"kind":  rapid.SampledFrom([]string{"a", "b", "c"}).Draw(rt, "kind"),
		}
		if rapid.Bool().Draw(rt, "hasTags") {
			body["tags"] = rapid.SliceOfN(rapid.StringMatching(`[a-z]{0,4}`), 0, 3).Draw(rt, "tagList")
		}
		limit := ""
		if rapid.Bool().Draw(rt, "hasLimit") {
			limit = rapid.StringMatching(`[1-9]|[1-4][0-9]|50`).Draw(rt, "limit")
		}

		// Choose a non-empty set of fields to break.
		forced := rapid.SampledFrom(names).Draw(rt, "forced")
		want := map[string]bool{}
		for _, n := range names {
			if n == forced || rapid.Bool().Draw(rt, "break_"+n) {
				want[n] = true
			}
		}
		for _, n := range names {
			if !want[n] {
				continue
			}
			if n == "limit" {
				limit = rapid.SampledFrom(queryViolations).Draw(rt, "limitViolation")
				continue
			}
			vs := bodyViolations[n]
			v := vs[rapid.IntRange(0, len(vs)-1).Draw(rt, "violation_"+n)]
			if v.missing {
				delete(body, n)
			} else {
				body[n] = v.value
			}
		}

		raw, err := json.Marshal(body)
		if err != nil {
			rt.Fatal(err)
		}
		target := "/api/prop"
		if limit != "" {
			target += "?limit=" + limit
		}

		ran := false
		mux := http.NewServeMux()
		err = Mount(mux, propOps(), map[string]Handler{"prop.create": func(w http.ResponseWriter, r *http.Request) error {
			ran = true
			w.WriteHeader(http.StatusCreated)
			return nil
		}}, nil)
		if err != nil {
			rt.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", target, strings.NewReader(string(raw))))

		if ran {
			rt.Fatalf("handler ran for invalid request %s %s", target, raw)
		}
		if rec.Code != http.StatusBadRequest {
			rt.Fatalf("status = %d, want 400 for %s %s", rec.Code, target, raw)
		}
		var eb ErrorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &eb); err != nil {
			rt.Fatal(err)
		}
		if eb.Error.Code != CodeValidationFailed {
			rt.Fatalf("code = %q", eb.Error.Code)
		}

		var wantPaths []string
		for _, n := range names {
			if !want[n] {
				continue
			}
			if n == "limit" {
				wantPaths = append(wantPaths, "query.limit")
			} else {
				wantPaths = append(wantPaths, "body."+n)
			}
		}
		sort.Strings(wantPaths)
		got := map[string]bool{}
		for _, f := range eb.Error.Fields {
			// A failing array item (body.tags.0) belongs to its field (body.tags).
			p := f.Path
			if strings.HasPrefix(p, "body.tags.") {
				p = "body.tags"
			}
			got[p] = true
		}
		var gotPaths []string
		for p := range got {
			gotPaths = append(gotPaths, p)
		}
		sort.Strings(gotPaths)
		if strings.Join(gotPaths, ",") != strings.Join(wantPaths, ",") {
			rt.Fatalf("failing paths = %v, want %v for %s %s", gotPaths, wantPaths, target, raw)
		}
	})
}
