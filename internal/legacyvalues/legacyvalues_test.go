package legacyvalues

import "testing"

var legacyName = LegacyCodeGraphName

func TestMethod(t *testing.T) {
	cases := map[string]string{
		legacyName + "_extracted": "code_extracted",
		legacyName + "_inferred":  "code_inferred",
		"code_extracted":          "code_extracted",
		"semantic":                "semantic",
	}
	for in, want := range cases {
		if got := Method(in); got != want {
			t.Errorf("Method(%q)=%q want %q", in, got, want)
		}
	}
}
