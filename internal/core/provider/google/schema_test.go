package google

import (
	"encoding/json"
	"reflect"
	"testing"
)

func parseSchema(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNormalizeSchemaCases(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"dangling required",
			`{"type":"object","properties":{"a":{"type":"string"}},"required":["a","b"]}`,
			`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`},
		{"tuple items",
			`{"type":"array","items":[{"type":"string"},{"type":"number"}],"additionalItems":{"type":"boolean"}}`,
			`{"type":"array","prefixItems":[{"type":"string"},{"type":"number"}],"items":{"type":"boolean"}}`},
		{"recursive ref required",
			`{"type":"object","properties":{"next":{"$ref":"#"}},"required":["next"]}`,
			`{"type":"object","properties":{"next":{}},"required":["next"]}`},
		{"recursive ref optional kept",
			`{"type":"object","properties":{"next":{"$ref":"#"}}}`,
			`{"type":"object","properties":{"next":{"$ref":"#"}}}`},
		{"boolean exclusive",
			`{"type":"number","minimum":1,"exclusiveMinimum":true,"maximum":5,"exclusiveMaximum":false}`,
			`{"type":"number","exclusiveMinimum":1,"maximum":5}`},
		{"values untouched",
			`{"type":"object","properties":{"a":{"const":{"required":["x"],"items":[1]}}},"default":{"required":["y"]}}`,
			`{"type":"object","properties":{"a":{"const":{"required":["x"],"items":[1]}}},"default":{"required":["y"]}}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NormalizeSchema(parseSchema(t, c.in))
			want := parseSchema(t, c.want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v want %v", got, want)
			}
			if !reflect.DeepEqual(NormalizeSchema(got), got) {
				t.Fatalf("not idempotent: %v", got)
			}
		})
	}
}

func TestNormalizeSchemaNonMapAndInputUnchanged(t *testing.T) {
	if got := NormalizeSchema(nil); got == nil || len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	in := parseSchema(t, `{"properties":{"a":{}},"required":["b"]}`)
	NormalizeSchema(in)
	if !reflect.DeepEqual(in, parseSchema(t, `{"properties":{"a":{}},"required":["b"]}`)) {
		t.Fatal("input modified")
	}
}
