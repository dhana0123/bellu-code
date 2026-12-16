package config

import (
	"reflect"
	"testing"
)

func TestBelluScanKindsDefaults(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	cases := []struct {
		name     string
		env      map[string]string
		binaryOK bool
		want     []string
	}{
		{"retired kinds on with a binary", nil, true, []string{"secret", "code", "sbom", "misconfiguration", "ai_inventory", "posture"}},
		{"nothing without a binary", nil, false, nil},
		{"retired kind can be switched off", map[string]string{"BELLU_SCANNERS_BELLUSCAN_CODE": "false", "BELLU_SCANNERS_BELLUSCAN_SECRET": "false"}, true, []string{"sbom", "misconfiguration", "ai_inventory", "posture"}},
		{"sbom can be switched back to syft", map[string]string{"BELLU_SCANNERS_BELLUSCAN_SBOM": "false"}, true, []string{"secret", "code", "misconfiguration", "ai_inventory", "posture"}},
		{"kept kind needs its flag", map[string]string{"BELLU_SCANNERS_BELLUSCAN_VULNERABILITY": "true"}, true, []string{"secret", "code", "sbom", "misconfiguration", "vulnerability", "ai_inventory", "posture"}},
		{"explicit on works without a binary check", map[string]string{"BELLU_SCANNERS_BELLUSCAN_SBOM": "true"}, false, []string{"sbom"}},
	}
	for _, c := range cases {
		bc, err := LoadBelluScan(env(c.env))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := bc.Kinds(c.binaryOK); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	if _, err := LoadBelluScan(env(map[string]string{"BELLU_SCANNERS_BELLUSCAN_CODE": "maybe"})); err == nil {
		t.Error("invalid bool must fail")
	}
}
