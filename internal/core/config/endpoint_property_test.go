package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 4: Endpoint resolution
//
// **Validates: Requirements 3.9, 3.10, 15.12**

// srcKind is the state of one source (env value, config value).
type srcKind int

const (
	srcAbsent srcKind = iota
	srcValid
	srcInvalid
)

func genValidURL() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		scheme := rapid.SampledFrom([]string{"http", "https"}).Draw(t, "scheme")
		host := rapid.StringMatching(`[a-z][a-z0-9]{0,8}(\.[a-z]{2,5}){0,2}`).Draw(t, "host")
		port := rapid.SampledFrom([]string{"", ":8080", ":443"}).Draw(t, "port")
		path := rapid.StringMatching(`(/[a-z0-9]{1,6}){0,3}`).Draw(t, "path")
		return scheme + "://" + host + port + path
	})
}

// genInvalidURL yields non-blank text that is not an absolute http(s) URL.
func genInvalidURL() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.SampledFrom([]string{
			"ftp://example.com", "file:///etc/passwd", "example.com",
			"/relative/path", "//example.com", "http://", "https:///path",
			"javascript:alert(1)", "mailto:a@b.co", "http:/x", "not a url",
			"ws://example.com",
		}),
		rapid.StringMatching(`[a-z]{1,8}(\.[a-z]{2,4})?(/[a-z]{1,5})?`),
		rapid.StringMatching(`(ftp|ws|file|ssh)://[a-z]{1,8}`),
	)
}

func drawSource(t *rapid.T, label string, kinds int) (srcKind, string) {
	k := srcKind(rapid.IntRange(0, kinds).Draw(t, label+"Kind"))
	switch k {
	case srcValid:
		return k, genValidURL().Draw(t, label+"URL")
	case srcInvalid:
		return k, genInvalidURL().Draw(t, label+"URL")
	}
	return k, ""
}

// TestEndpointResolutionProperty covers precedence through Load for absent and
// valid sources. Load validates URLs against the config schema and drops a
// layer that fails, so invalid values are covered separately below.
func TestEndpointResolutionProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		name := rapid.SampledFrom(EndpointNames()).Draw(t, "name")
		key, envName, ok := EndpointSetting(name)
		if !ok {
			t.Fatalf("no setting for %s", name)
		}

		envKind, envVal := drawSource(t, "env", 1)
		cfgKind, cfgVal := drawSource(t, "cfg", 1)

		// Build default: the release and BSKG endpoints have a valid one, the
		// others have none.
		var defVal string
		switch name {
		case EndpointRelease:
			defVal = DefaultReleaseURL
		case EndpointBSKG:
			defVal = DefaultBSKGURL
		}

		home, err := os.MkdirTemp("", "endpoint-prop")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(home)

		if cfgKind != srcAbsent {
			var doc map[string]any
			if name == EndpointBSKG {
				doc = map[string]any{"bskg": map[string]any{"url": cfgVal}}
			} else {
				doc = map[string]any{"endpoints": map[string]any{name: cfgVal}}
			}
			b, _ := json.Marshal(doc)
			dir := GlobalDir(home)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "bellu.json"), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}

		getenv := func(n string) string {
			if n == envName && envKind != srcAbsent {
				return envVal
			}
			return ""
		}
		res, _ := Load(Options{Home: home, Getenv: getenv})
		got, st := res.Endpoint(name)

		// Reference model: the highest present source decides.
		var wantURL string
		var wantSt Status
		switch {
		case envKind != srcAbsent:
			wantURL, wantSt = envVal, statusOf(envKind)
		case cfgKind != srcAbsent:
			wantURL, wantSt = cfgVal, statusOf(cfgKind)
		case defVal != "":
			wantURL, wantSt = defVal, StatusOK
		default:
			wantSt = StatusUnset
		}
		if wantSt != StatusOK {
			wantURL = ""
		}
		if st != wantSt || got != wantURL {
			t.Fatalf("%s (%s, env %s): env=%d %q cfg=%d %q default=%q: got (%q, %s), want (%q, %s)",
				name, key, envName, envKind, envVal, cfgKind, cfgVal, defVal, got, st, wantURL, wantSt)
		}
	})
}

func statusOf(k srcKind) Status {
	if k == srcValid {
		return StatusOK
	}
	return StatusInvalid
}

func TestEndpointUnknownNameIsUnset(t *testing.T) {
	res, _ := Load(Options{Home: t.TempDir(), Getenv: func(string) string { return "" }})
	if u, st := res.Endpoint("nope"); u != "" || st != StatusUnset {
		t.Fatalf("got (%q, %s)", u, st)
	}
}

// setRaw stores raw as the value of the named endpoint in c.
func setRaw(c *Config, name, raw string) {
	if name == EndpointBSKG {
		c.BSKG = &BSKG{URL: raw}
		return
	}
	c.Endpoints = &Endpoints{}
	switch name {
	case EndpointInference:
		c.Endpoints.Inference = raw
	case EndpointCatalog:
		c.Endpoints.Catalog = raw
	case EndpointUpdate:
		c.Endpoints.Update = raw
	case EndpointInstall:
		c.Endpoints.Install = raw
	case EndpointRelease:
		c.Endpoints.Release = raw
	case EndpointConsole:
		c.Endpoints.Console = raw
	case EndpointAccount:
		c.Endpoints.Account = raw
	}
}

// TestEndpointInvalidValueIsRejected checks that the winning value, when it is
// not an absolute http(s) URL, gives invalid with no URL, whatever else is set.
func TestEndpointInvalidValueIsRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		name := rapid.SampledFrom(EndpointNames()).Draw(t, "name")
		bad := genInvalidURL().Draw(t, "bad")
		c := Default()
		setRaw(&c, name, bad)
		if u, st := EndpointFrom(c, name); u != "" || st != StatusInvalid {
			t.Fatalf("%s=%q: got (%q, %s), want (\"\", invalid)", name, bad, u, st)
		}
		// Blank means unset, never invalid.
		setRaw(&c, name, "")
		if u, st := EndpointFrom(c, name); u != "" || st != StatusUnset {
			t.Fatalf("%s blank: got (%q, %s), want (\"\", unset)", name, u, st)
		}
	})
}
