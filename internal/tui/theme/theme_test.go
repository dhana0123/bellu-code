package theme

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestEmbeddedMatchesWebFile(t *testing.T) {
	web, err := os.ReadFile("../../../web/packages/ui/src/brand/themes/bellu.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(web, belluJSON) {
		t.Fatal("bellu.json is stale; run go generate ./internal/tui/theme")
	}
}

func TestBelluResolvesBothModes(t *testing.T) {
	th, err := Bellu()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Mode{Light, Dark} {
		for _, tok := range []Token{"primary", "surface-base", "diffAdd", "diffDelete", "syntax-keyword"} {
			if _, err := th.Color(m, tok); err != nil {
				t.Errorf("%s: %v", m, err)
			}
		}
	}
	if c, _ := th.Color(Light, "primary"); c.Hex() != "#ff4a23" {
		t.Errorf("primary = %s", c.Hex())
	}
	// override beats v2/palette; var chain resolves
	if c, _ := th.Color(Light, "syntax-constant"); c.Hex() != "#007b80" {
		t.Errorf("syntax-constant = %s", c.Hex())
	}
}

func TestMissingToken(t *testing.T) {
	th, _ := Bellu()
	if _, err := th.Color(Dark, "no-such-token"); err == nil {
		t.Fatal("expected error")
	}
	_, err := ResolveMode(nil, map[string]string{"a": "var(--nope)"}, nil)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidJSON(t *testing.T) {
	if _, err := Parse([]byte("{not json")); err == nil {
		t.Fatal("expected error")
	}
}

func TestCycleAndHex(t *testing.T) {
	if _, err := ResolveMode(nil, map[string]string{"a": "var(--b)", "b": "var(--a)"}, nil); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("err = %v", err)
	}
	if _, err := ResolveMode(nil, map[string]string{"a": "0px 1px red"}, nil); err == nil {
		t.Fatal("expected non-color error for strict token")
	}
	if _, err := ResolveMode(nil, map[string]string{"a": "#12"}, nil); err == nil {
		t.Fatal("expected invalid hex")
	}
	r, err := ResolveMode(map[string]string{"x": "#abc"}, map[string]string{
		"surface-base": "#000000", "y": "#ffffff80", "x": "#f00"}, map[string]string{"x": "#00f"})
	if err != nil {
		t.Fatal(err)
	}
	if r["x"].Hex() != "#ff0000" {
		t.Errorf("x = %s", r["x"].Hex())
	}
	if r["y"].Hex() != "#808080" {
		t.Errorf("y = %s", r["y"].Hex())
	}
}
