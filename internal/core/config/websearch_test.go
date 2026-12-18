package config

import (
	"encoding/json"
	"testing"
)

func TestWebSearchForms(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{`{"websearch": false}`, "off"},
		{`{"websearch": {"provider": "exa"}}`, "exa"},
		{`{"websearch": {"provider": "tavily"}}`, "tavily"},
		{`{}`, ""},
	} {
		var c Config
		if err := json.Unmarshal([]byte(tc.in), &c); err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got := c.WebSearchChoice(); got != tc.want {
			t.Errorf("%s: choice %q, want %q", tc.in, got, tc.want)
		}
		out, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var back Config
		if err := json.Unmarshal(out, &back); err != nil || back.WebSearchChoice() != tc.want {
			t.Errorf("%s: round trip gave %s (%v)", tc.in, out, err)
		}
	}
	for _, bad := range []string{`true`, `{"provider": "bing"}`, `{}`, `{"provider": "exa", "extra": 1}`, `"exa"`} {
		var c Config
		if err := json.Unmarshal([]byte(`{"websearch": `+bad+`}`), &c); err == nil {
			t.Errorf("websearch %s: no error", bad)
		}
	}
}

func TestWebSearchMergeReplacesWhole(t *testing.T) {
	off, exa := WebSearchOff, WebSearch("exa")
	dst := Config{WebSearch: &off}
	Merge(&dst, Config{WebSearch: &exa})
	if dst.WebSearchChoice() != "exa" {
		t.Fatalf("got %q", dst.WebSearchChoice())
	}
	Merge(&dst, Config{WebSearch: &off})
	if dst.WebSearchChoice() != "off" {
		t.Fatalf("got %q", dst.WebSearchChoice())
	}
	Merge(&dst, Config{})
	if dst.WebSearchChoice() != "off" {
		t.Fatalf("unset layer changed it: %q", dst.WebSearchChoice())
	}
}
