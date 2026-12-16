package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const smallDoc = `{
  "openapi": "3.1.0",
  "info": {"title": "t", "version": "1"},
  "paths": {
    "/api/thing/{id}": {
      "get": {
        "operationId": "thing.get",
        "parameters": [{"in": "path", "name": "id", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}}}
      }
    }
  },
  "components": {"schemas": {"Thing": {"type": "object", "required": ["id"], "additionalProperties": false, "properties": {"id": {"type": "string", "minLength": 1}}}}}
}`

func runIn(t *testing.T, doc string, extra ...string) (int, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "openapi.json")
	if err := os.WriteFile(in, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "client")
	var so, se bytes.Buffer
	code := run(append([]string{"-in", in, "-out", out}, extra...), &so, &se)
	return code, se.String(), out, dir
}

func TestCommittedClientMatchesContract(t *testing.T) {
	var so, se bytes.Buffer
	code := run([]string{"-in", "../../api/openapi.json", "-out", "../../web/packages/client", "-check"}, &so, &se)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, se.String())
	}
}

func TestWritesFixedHeaderAndIsRepeatable(t *testing.T) {
	code, se, out, _ := runIn(t, smallDoc)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, se)
	}
	first := map[string][]byte{}
	for _, f := range []string{typesFile, decodeFile, operationsFile, eventsFile, arbitrariesFile} {
		b, err := os.ReadFile(filepath.Join(out, f))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(b), header) {
			t.Errorf("%s: missing fixed header", f)
		}
		first[f] = b
	}
	files, err := generate([]byte(smallDoc))
	if err != nil {
		t.Fatal(err)
	}
	for f, b := range files {
		if !bytes.Equal(first[f], b) {
			t.Errorf("%s: second run differs", f)
		}
	}
}

func TestCheckNamesEachDifferingFile(t *testing.T) {
	code, se, out, dir := runIn(t, smallDoc)
	if code != 0 {
		t.Fatal(se)
	}
	if err := os.WriteFile(filepath.Join(out, typesFile), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(out, eventsFile)); err != nil {
		t.Fatal(err)
	}
	var so, e bytes.Buffer
	code = run([]string{"-in", filepath.Join(dir, "openapi.json"), "-out", out, "-check"}, &so, &e)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	for _, f := range []string{typesFile, eventsFile} {
		if !strings.Contains(e.String(), f) {
			t.Errorf("-check output does not name %s: %s", f, e.String())
		}
	}
	if strings.Contains(e.String(), decodeFile) {
		t.Errorf("-check names an unchanged file: %s", e.String())
	}
}

func TestInvalidInputExitsOneWithPointerAndWritesNothing(t *testing.T) {
	cases := []struct{ name, doc, pointer string }{
		{"unknown ref", strings.Replace(smallDoc, `"properties": {"id": {"type": "string", "minLength": 1}}`,
			`"properties": {"id": {"$ref": "#/components/schemas/Nope"}}`, 1),
			"/components/schemas/Thing/properties/id/$ref"},
		{"unsupported keyword", strings.Replace(smallDoc, `"minLength": 1`, `"multipleOf": 2`, 1),
			"/components/schemas/Thing/properties/id/multipleOf"},
		{"undeclared path parameter", strings.Replace(smallDoc, `"parameters": [{"in": "path", "name": "id", "required": true, "schema": {"type": "string"}}],`, "", 1),
			"/paths/~1api~1thing~1{id}/get/parameters"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, se, out, _ := runIn(t, c.doc)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if !strings.Contains(se, c.pointer) {
				t.Errorf("stderr %q does not contain pointer %s", se, c.pointer)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("output directory was created: %v", err)
			}
		})
	}
}
