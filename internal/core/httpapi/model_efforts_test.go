package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
)

// TestModelListEfforts: GET /api/model carries efforts for a reasoning model and [] (not null) for a plain one.
func TestModelListEfforts(t *testing.T) {
	e := newEnv(t)
	cat, err := catalog.New(catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e.core.d.Catalog = cat
	rec := e.do("GET", "/api/model", "")
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var raw struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	var sawPlain, sawThink bool
	for _, m := range raw.Data {
		var pid, mid string
		var reasoning bool
		_ = json.Unmarshal(m["provider_id"], &pid)
		_ = json.Unmarshal(m["model_id"], &mid)
		_ = json.Unmarshal(m["reasoning"], &reasoning)
		efforts, present := m["efforts"]
		if !present || string(efforts) == "null" {
			t.Fatalf("%s/%s: efforts = %q, want a JSON array", pid, mid, efforts)
		}
		var list []string
		if err := json.Unmarshal(efforts, &list); err != nil {
			t.Fatal(err)
		}
		if !reasoning {
			sawPlain = true
			if string(efforts) != "[]" {
				t.Fatalf("%s/%s plain model efforts = %s, want []", pid, mid, efforts)
			}
		}
		if pid == "anthropic" && mid == "claude-sonnet-4-6" {
			sawThink = true
			have := map[string]bool{}
			for _, x := range list {
				have[x] = true
			}
			for _, want := range []string{"low", "medium", "high"} {
				if !have[want] {
					t.Fatalf("claude-sonnet-4-6 efforts = %v, missing %s", list, want)
				}
			}
		}
	}
	if !sawThink || !sawPlain {
		t.Fatalf("catalog lacks a reasoning (%v) or plain (%v) model", sawThink, sawPlain)
	}
}
