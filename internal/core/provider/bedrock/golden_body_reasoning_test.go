package bedrock

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var update = flag.Bool("update", false, "rewrite testdata/golden_body_<protocol>_<model>.json")

// goldenVariantModel returns the ModelInfo and supports of the named entry of
// the OpenCode Variant.resolve table.
func goldenVariantModel(t *testing.T, name string) (provider.ModelInfo, []provider.Support) {
	t.Helper()
	raw, err := os.ReadFile("../variant/testdata/opencode_variants.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Models []struct {
			Name  string `json:"name"`
			Input struct {
				Package    string               `json:"package"`
				ProviderID string               `json:"providerID"`
				ModelID    string               `json:"modelID"`
				Limit      struct{ Output int } `json:"limit"`
				Supports   []struct {
					Type   string    `json:"type"`
					Values *[]string `json:"values"`
					Min    *int      `json:"min"`
					Max    *int      `json:"max"`
				} `json:"supports"`
			} `json:"input"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, g := range file.Models {
		if g.Name != name {
			continue
		}
		m := provider.ModelInfo{ProviderID: g.Input.ProviderID, ID: g.Input.ModelID, Package: g.Input.Package, OutputLimit: g.Input.Limit.Output, Reasoning: true}
		supports := []provider.Support{}
		for _, s := range g.Input.Supports {
			ps := provider.Support{Type: provider.SupportType(s.Type), Min: s.Min, Max: s.Max}
			if s.Values != nil {
				ps.HasValues, ps.Values = true, *s.Values
			}
			supports = append(supports, ps)
		}
		return m, supports
	}
	t.Fatalf("no entry %q in opencode_variants.json", name)
	return provider.ModelInfo{}, nil
}

type goldenCase struct {
	table  string // entry name in opencode_variants.json
	effort provider.Effort
}

func goldenRequest(t *testing.T, c goldenCase) provider.Request {
	m, supports := goldenVariantModel(t, c.table)
	m.Supports = supports
	return provider.Request{
		Model:     m.ID,
		Messages:  []provider.Message{{Role: provider.RoleUser, Text: "think about it"}},
		MaxOut:    32000,
		Reasoning: c.effort,
		Info:      &m,
	}
}

func checkReasoningGolden(t *testing.T, protocol, model string, body any) {
	t.Helper()
	got, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	model = strings.NewReplacer("/", "_", ":", "_").Replace(model)
	path := filepath.Join("testdata", "golden_body_"+protocol+"_"+model+".json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to record): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("body differs from %s\n got: %s\nwant: %s", path, got, want)
	}
}

// TestGoldenBodyReasoning pins the request body of reasoning models built
// from the OpenCode variant table, for one effort each.
//
// **Validates: Requirements 4.5, 4.6, 4.9, 4.11, 4.14, 4.15, 9.4, 12.1, 12.2, 12.3**
func TestGoldenBodyReasoning(t *testing.T) {
	cases := []goldenCase{
		{"bedrock-claude-4.6", provider.EffortHigh},
		{"bedrock-nova-2", provider.EffortMedium},
	}
	for _, c := range cases {
		t.Run(c.table, func(t *testing.T) {
			req := goldenRequest(t, c)
			var body map[string]any
			p := serve(t, []ev{{kind: "messageStart", payload: `{"role":"assistant"}`}, {kind: "messageStop", payload: `{"stopReason":"end_turn"}`}}, 200, "", nil, &body)
			if _, err := collect(t, p, req); err != nil {
				t.Fatal(err)
			}
			checkReasoningGolden(t, "bedrock", req.Model, body)
		})
	}
}
