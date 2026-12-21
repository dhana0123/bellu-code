package config

import (
	"strings"
	"testing"

	bellucfg "github.com/dhana0123/bellu-code/internal/config"
	"pgregory.net/rapid"
)

// Feature: onboarding-and-vuln-sources, Property 10: Own_Graph URL validation
//
// **Validates: Requirements 9.3**

const graphKey = "vuln.graph_url"

func genPath() *rapid.Generator[string] {
	return rapid.StringMatching(`(/[a-z0-9]{1,8}){0,3}`)
}

func genPort() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{"", ":8080", ":443"})
}

// genRemoteHost yields a non-loopback DNS name or public-looking IPv4.
func genRemoteHost() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.StringMatching(`[a-z]{3,8}\.(com|net|io|example)`),
		rapid.Custom(func(t *rapid.T) string {
			a := rapid.SampledFrom([]int{8, 10, 11, 126, 128, 172, 192, 200}).Draw(t, "a")
			b := rapid.IntRange(0, 255).Draw(t, "b")
			c := rapid.IntRange(0, 255).Draw(t, "c")
			d := rapid.IntRange(0, 255).Draw(t, "d")
			return strings.Join([]string{itoa(a), itoa(b), itoa(c), itoa(d)}, ".")
		}),
	)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func genLoopbackHost() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.Just("localhost"),
		rapid.Just("[::1]"),
		rapid.Custom(func(t *rapid.T) string {
			return "127." + itoa(rapid.IntRange(0, 255).Draw(t, "b")) + "." +
				itoa(rapid.IntRange(0, 255).Draw(t, "c")) + "." +
				itoa(rapid.IntRange(0, 255).Draw(t, "d"))
		}),
	)
}

func TestPropertyGraphURLHTTPSAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		u := "https://" + genRemoteHost().Draw(t, "host") + genPort().Draw(t, "port") + genPath().Draw(t, "path")
		if err := bellucfg.ValidateGraphURL(graphKey, u); err != nil {
			t.Fatalf("https URL %q rejected: %v", u, err)
		}
	})
}

func TestPropertyGraphURLHTTPLoopbackAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		u := "http://" + genLoopbackHost().Draw(t, "host") + genPort().Draw(t, "port") + genPath().Draw(t, "path")
		if err := bellucfg.ValidateGraphURL(graphKey, u); err != nil {
			t.Fatalf("loopback http URL %q rejected: %v", u, err)
		}
	})
}

func TestPropertyGraphURLHTTPRemoteRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		u := "http://" + genRemoteHost().Draw(t, "host") + genPort().Draw(t, "port") + genPath().Draw(t, "path")
		err := bellucfg.ValidateGraphURL(graphKey, u)
		if err == nil {
			t.Fatalf("non-loopback http URL %q accepted", u)
		}
		if !strings.Contains(err.Error(), graphKey) {
			t.Fatalf("error %q does not name %s", err, graphKey)
		}
	})
}

func TestPropertyGraphURLOtherSchemeRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		scheme := rapid.SampledFrom([]string{"ftp", "file", "ws", "wss", "gopher", "javascript", "data", ""}).Draw(t, "scheme")
		host := rapid.OneOf(genRemoteHost(), genLoopbackHost()).Draw(t, "host")
		u := scheme + "://" + host + genPath().Draw(t, "path")
		if err := bellucfg.ValidateGraphURL(graphKey, u); err == nil {
			t.Fatalf("scheme %q URL %q accepted", scheme, u)
		}
	})
}

func TestPropertyGraphURLLengthBound(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		scheme := rapid.SampledFrom([]string{"https://example.com/", "http://localhost/", "http://[::1]:8080/"}).Draw(t, "prefix")
		// Total length straddles the 2048 limit.
		total := rapid.IntRange(2040, 2060).Draw(t, "total")
		u := scheme + strings.Repeat("a", total-len(scheme))
		err := bellucfg.ValidateGraphURL(graphKey, u)
		if total <= 2048 && err != nil {
			t.Fatalf("URL of %d chars rejected: %v", total, err)
		}
		if total > 2048 && err == nil {
			t.Fatalf("URL of %d chars accepted", total)
		}
	})
}

func TestPropertyGraphURLArbitraryString(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		err := bellucfg.ValidateGraphURL(graphKey, s)
		if err == nil && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
			t.Fatalf("%q accepted without an http(s) scheme", s)
		}
		if len(s) > 2048 && err == nil {
			t.Fatalf("over-long %q accepted", s)
		}
	})
}

func TestGraphURLExamples(t *testing.T) {
	for _, u := range []string{"http://example.com", "ftp://localhost", "", "https://", "http://10.0.0.1:8080"} {
		if bellucfg.ValidateGraphURL(graphKey, u) == nil {
			t.Errorf("%q accepted", u)
		}
	}
	for _, u := range []string{"https://graph.example.com", "http://127.1.2.3:9", "http://[::1]:80/x", "http://localhost"} {
		if err := bellucfg.ValidateGraphURL(graphKey, u); err != nil {
			t.Errorf("%q rejected: %v", u, err)
		}
	}
}
