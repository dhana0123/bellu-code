package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/httpapi"
)

func TestBuildMatchesCommittedDocument(t *testing.T) {
	got, err := Build()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("api/openapi.json is out of date; run go run ./tools/openapigen")
	}
}

func TestBuildIsDeterministicAndFormatted(t *testing.T) {
	a, err := Build()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Build()
	if !bytes.Equal(a, b) {
		t.Fatal("two builds differ")
	}
	if !bytes.HasSuffix(a, []byte("}\n")) || !bytes.HasPrefix(a, []byte("{\n  \"")) {
		t.Fatal("want 2-space indent and trailing newline")
	}
}

func TestDocumentContent(t *testing.T) {
	raw, err := Build()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenAPI    string                    `json:"openapi"`
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q", doc.OpenAPI)
	}
	for _, op := range httpapi.Ops() {
		if _, ok := doc.Paths[op.Path][strings.ToLower(op.Method)]; !ok {
			t.Errorf("core operation %s missing", op.Pattern())
		}
	}
	if _, ok := doc.Paths["/api/experimental/graph/changes"]["get"]; !ok {
		t.Error("bellud operation not merged")
	}
	ev := doc.Components.Schemas["Event"]
	one, _ := ev["oneOf"].([]any)
	if len(one) != len(httpapi.EventPayloads()) {
		t.Errorf("Event oneOf has %d variants, want %d", len(one), len(httpapi.EventPayloads()))
	}
	if d, _ := ev["discriminator"].(map[string]any); d["propertyName"] != "type" {
		t.Error("Event is not discriminated by type")
	}
	if bytes.Contains(raw, []byte(markerPrefix[:1])) || bytes.Contains(raw, []byte("u0000")) {
		t.Error("unresolved reference marker")
	}
}
