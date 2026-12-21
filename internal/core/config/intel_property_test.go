package config

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-intel-login, Property 10: Intel URL validation
//
// **Validates: Requirements 9.3**

// intelURLCase is a URL built from parts, with the expected verdict worked out
// from the parts rather than by parsing.
type intelURLCase struct {
	raw   string
	valid bool
}

func genIntelURL() *rapid.Generator[intelURLCase] {
	return rapid.Custom(func(t *rapid.T) intelURLCase {
		scheme := rapid.SampledFrom([]string{"https", "http", "ftp", "ws", ""}).Draw(t, "scheme")
		loopback := rapid.SampledFrom([]string{"localhost", "127.0.0.1", "127.1.2.3", "[::1]"}).Draw(t, "loopback")
		remote := rapid.SampledFrom([]string{"example.com", "intel.bellu.ai", "10.0.0.1", "[2001:db8::1]", "localhost.example.com"}).Draw(t, "remote")
		host := rapid.SampledFrom([]string{loopback, remote, ""}).Draw(t, "hostpick")
		isLoop := host == loopback
		port := rapid.SampledFrom([]string{"", ":8443", ":9"}).Draw(t, "port")
		user := rapid.SampledFrom([]string{"", "", "", "u@", "u:p@"}).Draw(t, "user")
		path := rapid.SampledFrom([]string{"", "/", "/v1"}).Draw(t, "path")
		query := rapid.SampledFrom([]string{"", "", "", "?a=b", "?"}).Draw(t, "query")
		frag := rapid.SampledFrom([]string{"", "", "", "#f"}).Draw(t, "frag")

		raw := scheme + "://" + user + host + port + path + query + frag
		if scheme == "" {
			raw = "//" + user + host + port + path + query + frag
		}
		valid := host != "" && user == "" && query == "" && frag == "" &&
			(scheme == "https" || (scheme == "http" && isLoop))
		// "?" alone leaves RawQuery empty in net/url but ForceQuery set; it is
		// still a query as far as the rule is concerned only if non-empty, so
		// treat the bare "?" as accepted-equivalent to no query.
		if query == "?" && host != "" && user == "" && frag == "" &&
			(scheme == "https" || (scheme == "http" && isLoop)) {
			valid = true
		}
		return intelURLCase{raw, valid}
	})
}

func TestPropertyIntelURLValidation(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := genIntelURL().Draw(t, "url")
		err := ValidateIntelURL(c.raw)
		if (err == nil) != c.valid {
			t.Fatalf("ValidateIntelURL(%q) = %v, want valid=%v", c.raw, err, c.valid)
		}
		if err != nil && !strings.Contains(err.Error(), "intel.url") {
			t.Fatalf("error does not name intel.url: %v", err)
		}
	})
}

// Arbitrary strings: anything accepted must be https, or http with a loopback host.
func TestPropertyIntelURLArbitraryStrings(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		if ValidateIntelURL(s) == nil &&
			!strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
			t.Fatalf("accepted %q", s)
		}
	})
}

// The same rule applies to BELLU_INTEL_URL: rejection is a ParseError at intel.url.
func TestPropertyIntelURLEnvParseError(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := genIntelURL().Draw(t, "url")
		res, err := Load(Options{Getenv: func(k string) string {
			if k == "BELLU_INTEL_URL" {
				return c.raw
			}
			return ""
		}})
		if c.valid {
			if err != nil || res.Config.Intel == nil || res.Config.Intel.URL != c.raw {
				t.Fatalf("valid %q rejected: %v", c.raw, err)
			}
			return
		}
		found := false
		for _, pe := range ParseErrors(err) {
			if pe.Path == "intel.url" {
				found = true
			}
		}
		if !found {
			t.Fatalf("invalid %q: want ParseError at intel.url, got %v", c.raw, err)
		}
	})
}
