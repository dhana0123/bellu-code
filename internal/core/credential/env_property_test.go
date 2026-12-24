package credential

import (
	"testing"

	"pgregory.net/rapid"
)

// Feature: adaptive-model-layer, Property 6: Environment credential order
//
// **Validates: Requirements 3.1, 3.2, 3.3**
func TestPropertyEnvironmentCredentialOrder(t *testing.T) {
	pool := []string{"", "A", "B", "C", "D"}
	vals := []string{"", " ", "v1", "v2", " v3 "}
	rapid.Check(t, func(rt *rapid.T) {
		names := rapid.SliceOfN(rapid.SampledFrom(pool), 0, 8).Draw(rt, "names")
		env := map[string]string{}
		for _, n := range pool {
			if n != "" && rapid.Bool().Draw(rt, "set_"+n) {
				env[n] = rapid.SampledFrom(vals).Draw(rt, "val_"+n)
			}
		}
		want, wantOK := "", false
		for _, n := range names {
			if n == "" {
				continue
			}
			if v := trim(env[n]); v != "" {
				want, wantOK = v, true
				break
			}
		}
		s := Open(t.TempDir())
		s.SetEnv(func(string) []string { return names }, func(n string) string { return env[n] })
		c, ok, err := s.Get("p")
		if err != nil {
			rt.Fatal(err)
		}
		if ok != wantOK || (ok && c.Key.Reveal() != want) {
			rt.Fatalf("names=%q env=%v got (%q,%v) want (%q,%v)", names, env, c.Key.Reveal(), ok, want, wantOK)
		}
		if s.HasCredentials("p") != wantOK {
			rt.Fatalf("HasCredentials mismatch")
		}
		if err := s.Set("p", Credential{Type: TypeKey, Key: Secret("stored")}); err != nil {
			rt.Fatal(err)
		}
		c, ok, _ = s.Get("p")
		if !ok || c.Key.Reveal() != "stored" {
			rt.Fatalf("stored credential must win, got %q", c.Key.Reveal())
		}
	})
}

func trim(s string) string {
	for len(s) > 0 && s[0] == ' ' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	return s
}
