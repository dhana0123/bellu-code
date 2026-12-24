package google

// Port of OpenCode ai/src/protocols/utils/gemini-json-schema.ts.
//
// Gemini's parametersJsonSchema accepts standard JSON Schema but rejects a few
// shapes that published tool schemas commonly contain. Only those are rewritten.

// schemaMaps are keywords whose value is a map of name -> schema.
var schemaMaps = map[string]bool{
	"properties":        true,
	"patternProperties": true,
	"$defs":             true,
	"definitions":       true,
	"dependentSchemas":  true,
	"dependencies":      true,
}

// valueKeys hold data, not schemas, and are never rewritten.
var valueKeys = map[string]bool{
	"const":             true,
	"default":           true,
	"enum":              true,
	"examples":          true,
	"dependentRequired": true,
}

// NormalizeSchema rewrites a tool JSON schema into a form Generate Content
// accepts. It returns a new map, never modifies s, and returns {} when the
// result is not an object.
func NormalizeSchema(s map[string]any) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	normalized, ok := normalizeNode(s).(map[string]any)
	if !ok {
		return map[string]any{}
	}
	defs := mapValues(normalized, func(key string, value any) any {
		if key != "$defs" && key != "definitions" {
			return value
		}
		m, ok := value.(map[string]any)
		if !ok {
			return value
		}
		return mapValues(m, func(name string, def any) any {
			return cutLoops(def, "#/"+key+"/"+name, false)
		})
	})
	out, ok := cutLoops(defs, "#", false).(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return out
}

func mapValues(m map[string]any, f func(key string, value any) any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = f(k, v)
	}
	return out
}

func normalizeList(list []any) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = normalizeNode(v)
	}
	return out
}

func normalizeNode(schema any) any {
	if list, ok := schema.([]any); ok {
		return normalizeList(list)
	}
	node, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	properties, _ := node["properties"].(map[string]any)
	out := make(map[string]any, len(node))
	for key, value := range node {
		if valueKeys[key] {
			out[key] = value
			continue
		}
		if schemaMaps[key] {
			if m, ok := value.(map[string]any); ok {
				out[key] = mapValues(m, func(_ string, v any) any { return normalizeNode(v) })
				continue
			}
		}
		switch key {
		case "required":
			// required may only name declared properties.
			if properties != nil {
				if names, ok := stringList(value); ok {
					kept := []any{}
					for _, n := range names {
						if _, has := properties[n]; has {
							kept = append(kept, n)
						}
					}
					out[key] = kept
					continue
				}
			}
		case "exclusiveMinimum", "exclusiveMaximum":
			// Draft-04 boolean exclusive bounds become the numeric form.
			if b, ok := value.(bool); ok {
				bound := "minimum"
				if key == "exclusiveMaximum" {
					bound = "maximum"
				}
				if b {
					if _, isNum := toFloat(node[bound]); isNum {
						out[key] = node[bound]
					}
				}
				continue
			}
		case "minimum":
			if node["exclusiveMinimum"] == true {
				continue
			}
		case "maximum":
			if node["exclusiveMaximum"] == true {
				continue
			}
		case "items":
			// Draft-07 tuples become prefixItems plus items (2020-12).
			if list, ok := value.([]any); ok {
				out["prefixItems"] = normalizeList(list)
				continue
			}
		case "additionalItems":
			if _, tuple := node["items"].([]any); tuple {
				out["items"] = normalizeNode(value)
				continue
			}
		}
		out[key] = normalizeNode(value)
	}
	return out
}

// cutLoops replaces a recursive $ref with {} unless the loop passes through an
// optional property or a potentially empty array.
func cutLoops(schema any, target string, safe bool) any {
	if list, ok := schema.([]any); ok {
		out := make([]any, len(list))
		for i, v := range list {
			out[i] = cutLoops(v, target, safe)
		}
		return out
	}
	node, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	if ref, _ := node["$ref"].(string); ref == target && !safe {
		return map[string]any{}
	}
	required := map[string]bool{}
	if names, ok := stringList(node["required"]); ok {
		for _, n := range names {
			required[n] = true
		}
	}
	return mapValues(node, func(key string, value any) any {
		if valueKeys[key] {
			return value
		}
		if key == "items" {
			min, _ := toFloat(node["minItems"])
			return cutLoops(value, target, safe || !(min > 0))
		}
		if m, ok := value.(map[string]any); ok {
			if key == "properties" {
				return mapValues(m, func(name string, child any) any {
					return cutLoops(child, target, safe || !required[name])
				})
			}
			if schemaMaps[key] {
				return mapValues(m, func(_ string, child any) any {
					return cutLoops(child, target, safe)
				})
			}
		}
		return cutLoops(value, target, safe)
	})
}

func stringList(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out, true
	}
	return nil, false
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
