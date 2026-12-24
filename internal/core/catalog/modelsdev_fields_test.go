package catalog

import (
	"reflect"
	"testing"
)

const devFixture = `{
 "acme": {"name":"Acme","npm":"@ai-sdk/openai-compatible","api":"https://acme.test/v1","env":["ACME_KEY","ACME_ALT"],
  "models": {
   "plain": {"name":"Plain","limit":{"context":1000,"output":100}},
   "think": {"name":"Think","family":"fam","status":"beta","reasoning":true,
     "reasoning_options":[{"type":"toggle"},{"type":"effort","values":["low",null,"null","default","high"]},{"type":"budget_tokens","min":1024,"max":8000}],
     "interleaved":{"field":"reasoning_content"},"limit":{"context":1000,"output":100}},
   "str": {"name":"Str","reasoning":true,"interleaved":"reasoning_text","limit":{"context":1000,"output":100}},
   "bool": {"name":"Bool","reasoning":true,"interleaved":true,"limit":{"context":1000,"output":100}},
   "noreason": {"name":"NR","reasoning_options":[{"type":"toggle"}],"limit":{"context":1000,"output":100}},
   "over": {"name":"Over","status":"alpha","provider":{"npm":"@ai-sdk/openai","api":"https://o.test","shape":"responses"},"limit":{"context":1000,"output":100}},
   "old": {"name":"Old","status":"deprecated","limit":{"context":1000,"output":100}},
   "broken": {"name":42,"limit":{"context":1000,"output":100}}
  }}}`

func TestModelsDevExtendedFields(t *testing.T) {
	snap, err := Parse([]byte(devFixture))
	if err != nil {
		t.Fatal(err)
	}
	p := snap["acme"]
	if p.NPM != "@ai-sdk/openai-compatible" || p.API != "https://acme.test/v1" || !reflect.DeepEqual(p.Env, []string{"ACME_KEY", "ACME_ALT"}) {
		t.Fatalf("provider fields: %+v", p)
	}
	if _, ok := p.Models["old"]; ok {
		t.Error("deprecated model kept")
	}
	if _, ok := p.Models["broken"]; ok {
		t.Error("undecodable model kept")
	}
	if m := p.Models["plain"]; m.Supports != nil || m.ReasoningField != "" || m.Family != "" || m.Status != "" ||
		m.Route != (RouteFields{NPM: "@ai-sdk/openai-compatible", API: "https://acme.test/v1"}) {
		t.Errorf("plain: %+v", m)
	}
	m := p.Models["think"]
	min, max := 1024, 8000
	want := []Support{
		{Type: "toggle"},
		{Type: "effort", Values: []string{"low", "high"}, HasValues: true},
		{Type: "budget_tokens", Min: &min, Max: &max},
	}
	if !reflect.DeepEqual(m.Supports, want) {
		t.Errorf("supports: %+v", m.Supports)
	}
	if m.Family != "fam" || m.Status != "beta" || m.ReasoningField != "reasoning_content" {
		t.Errorf("think: %+v", m)
	}
	if got := p.Models["str"].ReasoningField; got != "reasoning_text" {
		t.Errorf("string interleaved: %q", got)
	}
	if got := p.Models["bool"].ReasoningField; got != "" {
		t.Errorf("bool interleaved: %q", got)
	}
	if p.Models["noreason"].Supports != nil {
		t.Error("non-reasoning model has supports")
	}
	o := p.Models["over"]
	if o.Status != "alpha" || o.Route != (RouteFields{NPM: "@ai-sdk/openai", API: "https://o.test", Shape: "responses"}) {
		t.Errorf("override: %+v", o)
	}
}

func TestBundledLayoutExtendedFields(t *testing.T) {
	snap, err := Parse([]byte(`{"providers":{"p":{"name":"P","npm":"n","api":"u","env":["K"],"models":{
	 "m":{"name":"M","limit":{"context":1,"output":1},"family":"f","status":"beta","route":{"npm":"x"},
	  "supports":[{"type":"toggle"}],"reasoning_field":"rf","max_tokens_field":"max_tokens"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := snap["p"]
	m := p.Models["m"]
	if p.NPM != "n" || p.API != "u" || p.Env[0] != "K" || m.Family != "f" || m.Status != "beta" || m.Route.NPM != "x" ||
		len(m.Supports) != 1 || m.ReasoningField != "rf" || m.MaxTokensField != "max_tokens" {
		t.Errorf("%+v %+v", p, m)
	}
}

// Excerpt of the live models.dev shape: explicit tiers win over the
// context_over_200k duplicate; the legacy field alone becomes a 200k tier.
const tierFixture = `{
 "p": {"name":"P","models":{
  "both":{"name":"Both","limit":{"context":1000000,"output":100},
   "cost":{"input":2,"output":10,"cache_read":0.1,"cache_write":2.5,
    "tiers":[{"input":4,"output":15,"cache_read":0.2,"cache_write":5,"tier":{"type":"context","size":272000}}],
    "context_over_200k":{"input":4,"output":15,"cache_read":0.2,"cache_write":5}}},
  "legacy":{"name":"Legacy","limit":{"context":1000000,"output":100},
   "cost":{"input":2,"output":12,"cache_read":0.2,"context_over_200k":{"input":4,"output":18,"cache_read":0.4}}},
  "flat":{"name":"Flat","limit":{"context":1000,"output":100},"cost":{"input":1,"output":2}}
 }}}`

func TestModelsDevCostTiers(t *testing.T) {
	snap, err := Parse([]byte(tierFixture))
	if err != nil {
		t.Fatal(err)
	}
	f := func(v float64) *float64 { return &v }
	ms := snap["p"].Models
	if got := ms["both"].Cost.Tiers; !reflect.DeepEqual(got, []CostTier{{OverTokens: 272000, Input: f(4), Output: f(15), CacheRead: f(0.2), CacheWrite: f(5)}}) {
		t.Errorf("both: %+v", got)
	}
	if got := ms["legacy"].Cost.Tiers; !reflect.DeepEqual(got, []CostTier{{OverTokens: 200000, Input: f(4), Output: f(18), CacheRead: f(0.4)}}) {
		t.Errorf("legacy: %+v", got)
	}
	if ms["flat"].Cost.Tiers != nil {
		t.Errorf("flat: %+v", ms["flat"].Cost.Tiers)
	}
}
