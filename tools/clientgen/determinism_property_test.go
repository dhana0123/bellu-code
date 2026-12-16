package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 8: Client generation is deterministic
//
// **Validates: Requirements 5.3**

// leafSchema draws a scalar or array-of-scalar schema using only keywords the
// generator supports.
func leafSchema(t *rapid.T, label string) map[string]any {
	switch rapid.IntRange(0, 6).Draw(t, label+"-kind") {
	case 0:
		s := map[string]any{"type": "string"}
		if rapid.Bool().Draw(t, label+"-minlen") {
			s["minLength"] = rapid.IntRange(0, 5).Draw(t, label+"-minlen-n")
		}
		return s
	case 1:
		s := map[string]any{"type": "integer"}
		if rapid.Bool().Draw(t, label+"-min") {
			s["minimum"] = rapid.IntRange(-5, 5).Draw(t, label+"-min-n")
		}
		return s
	case 2:
		return map[string]any{"type": "number"}
	case 3:
		return map[string]any{"type": "boolean"}
	case 4:
		vals := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,6}`), 1, 4, rapid.ID[string]).Draw(t, label+"-enum")
		list := make([]any, len(vals))
		for i, v := range vals {
			list[i] = v
		}
		return map[string]any{"type": "string", "enum": list}
	case 5:
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	default:
		return map[string]any{"type": []any{"string", "null"}}
	}
}

// drawDocument draws a valid OpenAPI 3.1 document. Schema references only point
// to lower-numbered schemas, so the reference graph has no cycles.
func drawDocument(t *rapid.T) []byte {
	nSchemas := rapid.IntRange(0, 5).Draw(t, "schemas")
	schemas := map[string]any{}
	names := make([]string, nSchemas)
	for i := 0; i < nSchemas; i++ {
		name := fmt.Sprintf("Item%d", i)
		if rapid.Bool().Draw(t, "dotted") {
			name = fmt.Sprintf("Group.Item%d", i)
		}
		names[i] = name
		nProps := rapid.IntRange(0, 4).Draw(t, "props")
		props := map[string]any{}
		var required []any
		for p := 0; p < nProps; p++ {
			key := fmt.Sprintf("field%d", p)
			label := fmt.Sprintf("s%d-%s", i, key)
			if i > 0 && rapid.IntRange(0, 3).Draw(t, label+"-isref") == 0 {
				target := names[rapid.IntRange(0, i-1).Draw(t, label+"-target")]
				props[key] = map[string]any{"$ref": refPrefix + target}
			} else {
				props[key] = leafSchema(t, label)
			}
			if rapid.Bool().Draw(t, label+"-req") {
				required = append(required, key)
			}
		}
		s := map[string]any{"type": "object", "properties": props, "additionalProperties": rapid.Bool().Draw(t, "addl")}
		if len(required) > 0 {
			s["required"] = required
		}
		if rapid.Bool().Draw(t, "described") {
			s["description"] = rapid.StringMatching(`[A-Za-z ]{0,20}`).Draw(t, "desc")
		}
		schemas[name] = s
	}

	// Optional Event union, discriminated by "type".
	nEvents := rapid.IntRange(0, 3).Draw(t, "events")
	if nEvents > 0 {
		var variants []any
		mapping := map[string]any{}
		for e := 0; e < nEvents; e++ {
			tag := fmt.Sprintf("thing.event%d", e)
			ename := fmt.Sprintf("Event%d", e)
			schemas[ename] = map[string]any{
				"type":     "object",
				"required": []any{"type"},
				"properties": map[string]any{
					"type":    map[string]any{"const": tag},
					"payload": leafSchema(t, ename),
				},
			}
			variants = append(variants, map[string]any{"$ref": refPrefix + ename})
			mapping[tag] = refPrefix + ename
		}
		schemas["Event"] = map[string]any{
			"oneOf":         variants,
			"discriminator": map[string]any{"propertyName": "type", "mapping": mapping},
		}
	}

	// Operations: ids "g<i>.op<j>" never nest inside one another.
	paths := map[string]any{}
	nGroups := rapid.IntRange(0, 3).Draw(t, "groups")
	for g := 0; g < nGroups; g++ {
		nOps := rapid.IntRange(1, 3).Draw(t, "ops")
		for o := 0; o < nOps; o++ {
			label := fmt.Sprintf("op%d.%d", g, o)
			path := fmt.Sprintf("/api/g%d/op%d", g, o)
			op := map[string]any{"operationId": fmt.Sprintf("g%d.op%d", g, o)}
			var params []any
			if rapid.Bool().Draw(t, label+"-pathparam") {
				path += "/{id}"
				params = append(params, map[string]any{"in": "path", "name": "id", "required": true, "schema": map[string]any{"type": "string"}})
			}
			if rapid.Bool().Draw(t, label+"-query") {
				params = append(params, map[string]any{"in": "query", "name": "limit", "schema": map[string]any{"type": "integer", "minimum": 1}})
			}
			if len(params) > 0 {
				op["parameters"] = params
			}
			method := rapid.SampledFrom([]string{"get", "post", "put", "patch", "delete"}).Draw(t, label+"-method")
			if nSchemas > 0 && method != "get" && method != "delete" && rapid.Bool().Draw(t, label+"-body") {
				target := names[rapid.IntRange(0, nSchemas-1).Draw(t, label+"-body-target")]
				op["requestBody"] = map[string]any{
					"required": rapid.Bool().Draw(t, label+"-body-req"),
					"content":  map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": refPrefix + target}}},
				}
			}
			resp := map[string]any{"description": "OK"}
			if nSchemas > 0 && rapid.Bool().Draw(t, label+"-resp") {
				target := names[rapid.IntRange(0, nSchemas-1).Draw(t, label+"-resp-target")]
				resp["content"] = map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": refPrefix + target}}}
			}
			op["responses"] = map[string]any{"200": resp}
			item, _ := paths[path].(map[string]any)
			if item == nil {
				item = map[string]any{}
				paths[path] = item
			}
			item[method] = op
		}
	}

	doc := map[string]any{
		"openapi":    "3.1.0",
		"info":       map[string]any{"title": "t", "version": "1"},
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}
	indent := rapid.SampledFrom([]string{"", "  ", "\t"}).Draw(t, "indent")
	raw, err := json.MarshalIndent(doc, "", indent)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func readTree(t *rapid.T, root string) map[string][]byte {
	out := map[string][]byte{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProperty8ClientGenerationIsDeterministic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := drawDocument(t)

		first, err := generate(raw)
		if err != nil {
			t.Fatalf("generator rejected a valid document: %v\n%s", err, raw)
		}
		second, err := generate(raw)
		if err != nil {
			t.Fatalf("second run failed: %v", err)
		}
		if len(first) != len(second) {
			t.Fatalf("file sets differ: %d vs %d files", len(first), len(second))
		}
		for name, b := range first {
			if !bytes.Equal(b, second[name]) {
				t.Fatalf("%s differs between two runs", name)
			}
			if !strings.HasPrefix(string(b), header) {
				t.Fatalf("%s lacks the fixed header", name)
			}
		}

		// Two runs of the command into different directories, and -check on the
		// result, agree byte for byte.
		dir, err := os.MkdirTemp("", "clientgen-prop")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		in := filepath.Join(dir, "openapi.json")
		if err := os.WriteFile(in, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		outA, outB := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		var so, se bytes.Buffer
		for _, out := range []string{outA, outB} {
			if code := run([]string{"-in", in, "-out", out}, &so, &se); code != 0 {
				t.Fatalf("run exit %d: %s", code, se.String())
			}
		}
		a, b := readTree(t, outA), readTree(t, outB)
		if len(a) != len(first) {
			t.Fatalf("command wrote %d files, generate returned %d", len(a), len(first))
		}
		for name, content := range a {
			if !bytes.Equal(content, b[name]) {
				t.Fatalf("%s differs between two command runs", name)
			}
			if !bytes.Equal(content, first[name]) {
				t.Fatalf("%s on disk differs from generate()", name)
			}
		}
		se.Reset()
		if code := run([]string{"-in", in, "-out", outA, "-check"}, &so, &se); code != 0 {
			t.Fatalf("-check after generation exit %d: %s", code, se.String())
		}
	})
}
