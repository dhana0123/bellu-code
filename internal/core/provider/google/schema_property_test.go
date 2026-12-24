package google

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var propNames = []string{"a", "b", "c", "d"}

// genData produces const/default/enum payloads that look like schemas.
func genData(t *rapid.T, label string) any {
	return rapid.OneOf(
		rapid.Just[any](map[string]any{"required": []any{"x"}, "items": []any{1.0, 2.0}}),
		rapid.Just[any](map[string]any{"exclusiveMinimum": true, "minimum": 1.0, "$ref": "#"}),
		rapid.Just[any]([]any{map[string]any{"items": []any{}}}),
		rapid.Just[any]("s"),
	).Draw(t, label)
}

// genSchema draws a recursive schema. When valid is true it only draws shapes
// that are already valid for Generate Content.
func genSchema(t *rapid.T, depth int, valid bool, label string) map[string]any {
	kinds := []string{"string", "number"}
	if depth > 0 {
		kinds = append(kinds, "object", "array")
	}
	kind := rapid.SampledFrom(kinds).Draw(t, label+".kind")
	node := map[string]any{"type": kind}
	if rapid.Bool().Draw(t, label+".hasData") {
		key := rapid.SampledFrom([]string{"const", "default", "enum"}).Draw(t, label+".dataKey")
		v := genData(t, label+".data")
		if key == "enum" {
			v = []any{v}
		}
		node[key] = v
	}
	switch kind {
	case "number":
		if rapid.Bool().Draw(t, label+".bounds") {
			node["minimum"] = 0.0
			node["maximum"] = 10.0
			if valid {
				node["exclusiveMinimum"] = -1.0
			} else if rapid.Bool().Draw(t, label+".exMinBool") {
				node["exclusiveMinimum"] = rapid.Bool().Draw(t, label+".exMin")
			}
			if !valid && rapid.Bool().Draw(t, label+".exMaxBool") {
				node["exclusiveMaximum"] = rapid.Bool().Draw(t, label+".exMax")
			}
		}
	case "object":
		n := rapid.IntRange(0, 3).Draw(t, label+".nprops")
		props := map[string]any{}
		for i := 0; i < n; i++ {
			props[propNames[i]] = genSchema(t, depth-1, valid, label+".p"+propNames[i])
		}
		if n > 0 {
			node["properties"] = props
			req := []any{}
			for i := 0; i < n; i++ {
				if rapid.Bool().Draw(t, label+".req"+propNames[i]) {
					req = append(req, propNames[i])
				}
			}
			if !valid && rapid.Bool().Draw(t, label+".dangling") {
				req = append(req, "missing")
			}
			if len(req) > 0 {
				node["required"] = req
			}
		}
	case "array":
		if rapid.Bool().Draw(t, label+".tuple") && !valid {
			m := rapid.IntRange(0, 2).Draw(t, label+".ntuple")
			items := []any{}
			for i := 0; i < m; i++ {
				items = append(items, genSchema(t, depth-1, valid, label+".t"))
			}
			node["items"] = items
			if rapid.Bool().Draw(t, label+".addl") {
				node["additionalItems"] = genSchema(t, depth-1, valid, label+".addl")
			}
		} else {
			node["items"] = genSchema(t, depth-1, valid, label+".items")
		}
		if rapid.Bool().Draw(t, label+".minItems") {
			node["minItems"] = 1.0
		}
	}
	if !valid && depth > 0 && rapid.Bool().Draw(t, label+".refnode") {
		node = map[string]any{"type": "object", "properties": map[string]any{
			"v": node,
			"r": refNode(t, label+".ref"),
		}, "required": rapid.SampledFrom([]any{[]any{"r"}, []any{"v", "r"}, []any{}}).Draw(t, label+".rreq")}
	}
	return node
}

func refNode(t *rapid.T, label string) map[string]any {
	return map[string]any{"$ref": rapid.SampledFrom([]string{"#", "#/$defs/x"}).Draw(t, label)}
}

// genRoot wraps a schema with $defs.x and refs so recursion shows up.
func genRoot(t *rapid.T, valid bool) map[string]any {
	root := genSchema(t, 3, valid, "root")
	if valid {
		return root
	}
	def := genSchema(t, 2, valid, "def")
	root["$defs"] = map[string]any{"x": def}
	if rapid.Bool().Draw(t, "rootRefProp") {
		if props, ok := root["properties"].(map[string]any); ok {
			props["rec"] = refNode(t, "rootRef")
			if rapid.Bool().Draw(t, "rootRefReq") {
				root["required"] = append(toAnySlice(root["required"]), "rec")
			}
		}
	}
	return root
}

func toAnySlice(v any) []any {
	l, _ := v.([]any)
	return l
}

// checkValid walks out and reports violations of Property 24 (other than
// recursion, which needs the ref target).
func checkValid(node any, path string) string {
	switch n := node.(type) {
	case []any:
		for i, v := range n {
			if msg := checkValid(v, path+"[]"); msg != "" {
				return msg
			}
			_ = i
		}
	case map[string]any:
		props, _ := n["properties"].(map[string]any)
		if req, ok := n["required"].([]any); ok {
			for _, r := range req {
				name, _ := r.(string)
				if _, has := props[name]; !has {
					return path + ": required " + name + " has no property"
				}
			}
		}
		if _, ok := n["items"].([]any); ok {
			return path + ": array items"
		}
		for _, k := range []string{"exclusiveMinimum", "exclusiveMaximum"} {
			if _, ok := n[k].(bool); ok {
				return path + ": boolean " + k
			}
		}
		for k, v := range n {
			if valueKeys[k] {
				continue
			}
			if schemaMaps[k] {
				if m, ok := v.(map[string]any); ok {
					for name, child := range m {
						if msg := checkValid(child, path+"/"+k+"/"+name); msg != "" {
							return msg
						}
					}
					continue
				}
			}
			if msg := checkValid(v, path+"/"+k); msg != "" {
				return msg
			}
		}
	}
	return ""
}

// unguarded reports whether a $ref equal to target is reachable from node
// without crossing an optional property or a possibly empty array.
func unguarded(node any, target string, safe bool) bool {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if unguarded(v, target, safe) {
				return true
			}
		}
	case map[string]any:
		if ref, _ := n["$ref"].(string); ref == target && !safe {
			return true
		}
		required := map[string]bool{}
		if req, ok := n["required"].([]any); ok {
			for _, r := range req {
				if s, ok := r.(string); ok {
					required[s] = true
				}
			}
		}
		for k, v := range n {
			if valueKeys[k] {
				continue
			}
			switch {
			case k == "items":
				min, _ := toFloat(n["minItems"])
				if unguarded(v, target, safe || !(min > 0)) {
					return true
				}
			case k == "properties":
				if m, ok := v.(map[string]any); ok {
					for name, child := range m {
						if unguarded(child, target, safe || !required[name]) {
							return true
						}
					}
				}
			case schemaMaps[k]:
				if m, ok := v.(map[string]any); ok {
					for _, child := range m {
						if unguarded(child, target, safe) {
							return true
						}
					}
				}
			default:
				if unguarded(v, target, safe) {
					return true
				}
			}
		}
	}
	return false
}

func TestSchemaNormalizationValidProperty(t *testing.T) {
	// Feature: adaptive-model-layer, Property 24: Normalized Gemini schemas are valid
	// **Validates: Requirements 9.1, 9.2, 9.3**
	rapid.Check(t, func(t *rapid.T) {
		in := genRoot(t, false)
		out := NormalizeSchema(in)
		if msg := checkValid(out, "#"); msg != "" {
			t.Fatalf("%s\nin=%v\nout=%v", msg, in, out)
		}
		if unguarded(out, "#", false) {
			t.Fatalf("unguarded recursive #\nin=%v\nout=%v", in, out)
		}
		if defs, ok := out["$defs"].(map[string]any); ok {
			for name, def := range defs {
				if unguarded(def, "#/$defs/"+name, false) {
					t.Fatalf("unguarded recursive def %s\nin=%v\nout=%v", name, in, out)
				}
			}
		}
	})
}

func TestSchemaNormalizationIdempotentProperty(t *testing.T) {
	// Feature: adaptive-model-layer, Property 25: Schema normalization is idempotent and keeps valid schemas
	// **Validates: Requirements 9.5, 9.6**
	rapid.Check(t, func(t *rapid.T) {
		in := genRoot(t, false)
		once := NormalizeSchema(in)
		twice := NormalizeSchema(once)
		if !reflect.DeepEqual(once, twice) {
			t.Fatalf("not idempotent\nin=%v\nonce=%v\ntwice=%v", in, once, twice)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		in := genRoot(t, true)
		if msg := checkValid(in, "#"); msg != "" {
			t.Skip("generator produced an invalid schema: " + msg)
		}
		if out := NormalizeSchema(in); !reflect.DeepEqual(in, out) {
			t.Fatalf("valid schema changed\nin=%v\nout=%v", in, out)
		}
	})
}

func TestSchemaNormalizationMatchesOpenCode(t *testing.T) {
	// Feature: adaptive-model-layer, Property 25: Schema normalization is idempotent and keeps valid schemas
	// **Validates: Requirements 9.5, 9.6**
	raw, err := os.ReadFile("testdata/opencode_schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Schemas []struct {
			Name   string         `json:"name"`
			Input  map[string]any `json:"input"`
			Output map[string]any `json:"output"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Schemas) == 0 {
		t.Fatal("no shared schemas")
	}
	for _, c := range file.Schemas {
		t.Run(strings.ReplaceAll(c.Name, " ", "_"), func(t *testing.T) {
			got := NormalizeSchema(c.Input)
			if !reflect.DeepEqual(got, c.Output) {
				t.Fatalf("got %v want %v", got, c.Output)
			}
		})
	}
}
