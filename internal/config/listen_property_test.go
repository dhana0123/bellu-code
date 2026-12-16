package config

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 27: Authentication and bind rules
// **Validates: Requirements 12.5, 12.7**

func genLoopbackHost() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.Just("localhost"),
		rapid.Just("::1"),
		rapid.Map(rapid.SliceOfN(rapid.IntRange(0, 255), 3, 3), func(o []int) string {
			return fmt.Sprintf("127.%d.%d.%d", o[0], o[1], o[2])
		}),
	)
}

func genRemoteHost() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.Just("0.0.0.0"),
		rapid.Just("::"),
		rapid.Just(""),
		// IPv4 outside 127.0.0.0/8.
		rapid.Map(rapid.SliceOfN(rapid.IntRange(0, 255), 4, 4), func(o []int) string {
			if o[0] == 127 {
				o[0] = 10
			}
			return fmt.Sprintf("%d.%d.%d.%d", o[0], o[1], o[2], o[3])
		}),
		// DNS-style names other than "localhost".
		rapid.Map(rapid.StringMatching(`[a-z][a-z0-9-]{0,10}\.[a-z]{2,6}`), func(s string) string { return s }),
		rapid.Map(rapid.IntRange(0, 0xffff), func(n int) string { return fmt.Sprintf("2001:db8::%x", n) }),
	)
}

func TestPropertyValidateListenRule(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loop := rapid.Bool().Draw(t, "loopback")
		var host string
		if loop {
			host = genLoopbackHost().Draw(t, "host")
		} else {
			host = genRemoteHost().Draw(t, "host")
		}
		password := rapid.OneOf(rapid.Just(""), rapid.StringN(1, 30, -1)).Draw(t, "password")

		err := ValidateListen(host, password)
		wantFail := !loop && password == ""
		if (err != nil) != wantFail {
			t.Fatalf("ValidateListen(%q, %q) err=%v, want failure=%v", host, password, err, wantFail)
		}
		if err != nil && !strings.Contains(err.Error(), "a password is required") {
			t.Fatalf("error %q lacks %q", err, "a password is required")
		}
	})
}
