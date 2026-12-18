package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compile(t *testing.T, file string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("../../../schema/" + file)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(file, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(file)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, s *jsonschema.Schema, doc string) error {
	t.Helper()
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

func TestDefaultValidatesAndKeepsSchemaDefaults(t *testing.T) {
	s := compile(t, "config.schema.json")
	b, err := json.Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(t, s, string(b)); err != nil {
		t.Fatalf("Default() violates schema: %v\n%s", err, b)
	}
	// schema `default` tags must equal Default().
	raw, _ := os.ReadFile("../../../schema/config.schema.json")
	var sch map[string]any
	_ = json.Unmarshal(raw, &sch)
	var def map[string]any
	_ = json.Unmarshal(b, &def)
	props := sch["properties"].(map[string]any)
	for _, sec := range []string{"compaction", "server", "endpoints", "runtime", "scanner", "bskg", "tool_output"} {
		ref := props[sec].(map[string]any)["$ref"].(string)
		fields := sch["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)["properties"].(map[string]any)
		for k, f := range fields {
			d, ok := f.(map[string]any)["default"]
			if !ok {
				continue
			}
			if got := def[sec].(map[string]any)[k]; got != d {
				t.Errorf("%s.%s: schema default %v, Default() %v", sec, k, d, got)
			}
		}
	}
}

func TestSchemaRejects(t *testing.T) {
	s := compile(t, "config.schema.json")
	for name, doc := range map[string]string{
		"unknown key":      `{"nope":1}`,
		"bad update":       `{"update":"sometimes"}`,
		"retries too high": `{"runtime":{"max_retries":11}}`,
		"idle too low":     `{"runtime":{"stream_idle_timeout_s":9}}`,
		"batch too high":   `{"bskg":{"batch_size":1001}}`,
		"bad model":        `{"model":"nomodel"}`,
		"local no command": `{"mcp":{"x":{"type":"local"}}}`,
		"remote no url":    `{"mcp":{"x":{"type":"remote"}}}`,
		"bad action":       `{"permissions":{"shell":"maybe"}}`,
		"bad reserve":      `{"compaction":{"reserve_tokens":"ten"}}`,
		"negative reserve": `{"compaction":{"reserve_tokens":-1}}`,
		"keep too high":    `{"compaction":{"keep_tokens":100001}}`,
	} {
		if validate(t, s, doc) == nil {
			t.Errorf("%s: expected a schema error", name)
		}
	}
	for name, doc := range map[string]string{
		"permissions": `{"permissions":{"shell":{"*":"ask","rm -rf *":"deny"},"edit":"ask"}}`,
		"retries 0":   `{"runtime":{"max_retries":0}}`,
		"model":       `{"model":"bellu/fast#high"}`,
		"mcp":         `{"mcp":{"a":{"type":"local","command":["x"]},"b":{"type":"remote","url":"https://h"}}}`,
		"reserve n":   `{"compaction":{"reserve_tokens":8000,"keep_tokens":0,"precompute":true}}`,
		"reserve %":   `{"compaction":{"reserve_tokens":"12.5%"}}`,
	} {
		if err := validate(t, s, doc); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPermissionRuleKeepsOrder(t *testing.T) {
	in := `{"shell":{"*":"ask","git status*":"allow","rm -rf *":"deny"},"edit":"ask"}`
	var p Permissions
	if err := json.Unmarshal([]byte(in), &p); err != nil {
		t.Fatal(err)
	}
	got := p["shell"].Patterns
	if len(got) != 3 || got[0].Pattern != "*" || got[2].Pattern != "rm -rf *" || p["edit"].Action != "ask" {
		t.Fatalf("unexpected %+v", p)
	}
	out, _ := json.Marshal(p)
	if string(out) != `{"edit":"ask","shell":{"*":"ask","git status*":"allow","rm -rf *":"deny"}}` {
		t.Fatalf("got %s", out)
	}
	if json.Unmarshal([]byte(`{"shell":"maybe"}`), &p) == nil {
		t.Fatal("invalid action accepted")
	}
}

func TestThemeSchema(t *testing.T) {
	s := compile(t, "theme.schema.json")
	ok := `{"name":"N","id":"n-1","light":{"palette":{"neutral":"#fff","ink":"#000","primary":"#123456","success":"#0f0","warning":"#ff0","error":"#f00","info":"#00f"}},"dark":{"seeds":{"neutral":"#111","primary":"#222","success":"#333","warning":"#444","error":"#555","info":"#666","interactive":"#777","diffAdd":"#888","diffDelete":"#999"},"overrides":{"x":"var(--y)"}}}`
	if err := validate(t, s, ok); err != nil {
		t.Fatal(err)
	}
	if validate(t, s, `{"name":"N","id":"BAD","light":{},"dark":{}}`) == nil {
		t.Fatal("expected error")
	}
}

func TestReserveTokensForms(t *testing.T) {
	var c Compaction
	if err := json.Unmarshal([]byte(`{"reserve_tokens":8000}`), &c); err != nil {
		t.Fatal(err)
	}
	if n, ok := c.ReserveTokens.Tokens(); !ok || n != 8000 {
		t.Fatalf("tokens = %d %v", n, ok)
	}
	if err := json.Unmarshal([]byte(`{"reserve_tokens":"12.5%"}`), &c); err != nil {
		t.Fatal(err)
	}
	if p, ok := c.ReserveTokens.Percent(); !ok || p != 12.5 {
		t.Fatalf("percent = %v %v", p, ok)
	}
	out, _ := json.Marshal(c)
	if string(out) != `{"reserve_tokens":"12.5%"}` {
		t.Fatalf("got %s", out)
	}
	for _, bad := range []string{`"ten"`, `-1`, `"10"`, `1.5`} {
		if json.Unmarshal([]byte(`{"reserve_tokens":`+bad+`}`), &c) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
