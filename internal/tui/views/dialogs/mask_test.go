package dialogs

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"
)

func TestMaskShortSecretIsAllBullets(t *testing.T) {
	if got := Mask("abcd"); got != "••••" {
		t.Fatalf("got %q", got)
	}
	if got := Mask(""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskLongSecretShowsLastFour(t *testing.T) {
	got := Mask("sk-abcdefghijklmnop1234")
	if !strings.HasSuffix(got, "1234") || strings.Contains(got, "abcdefgh") {
		t.Fatalf("got %q", got)
	}
}

// Feature: bellu-code-tui, Property 35: Masked credentials reveal at most four trailing characters
// **Validates: Requirements 11.12**
func TestPropMaskRevealsAtMostFour(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringN(0, 80, -1).Draw(t, "secret")
		m := Mask(s)
		if utf8.RuneCountInString(m) != utf8.RuneCountInString(s) {
			t.Fatalf("length changed: %q -> %q", s, m)
		}
		r := []rune(m)
		plain := 0
		for i := len(r) - 1; i >= 0 && string(r[i]) != Bullet; i-- {
			plain++
		}
		if plain > 4 {
			t.Fatalf("more than 4 trailing characters shown: %q", m)
		}
		// Everything before the tail is bullets.
		for _, c := range r[:len(r)-plain] {
			if string(c) != Bullet {
				t.Fatalf("non-bullet before tail: %q", m)
			}
		}
	})
}

// Feature: bellu-code-tui, Property 35: no error text contains the credential
// **Validates: Requirements 11.12**
func TestPropRedactRemovesCredential(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		secret := rapid.StringMatching(`[A-Za-z0-9]{8,40}`).Draw(t, "secret")
		prefix := rapid.StringMatching(`[a-z ]{0,12}`).Draw(t, "prefix")
		suffix := rapid.StringMatching(`[a-z ]{0,12}`).Draw(t, "suffix")
		text := prefix + " bad key " + secret + " " + suffix
		out := Redact(text, secret)
		if strings.Contains(out, secret) {
			t.Fatalf("credential survived: %q", out)
		}
	})
}

func TestRedactRememberedAndShapes(t *testing.T) {
	ForgetSecrets()
	t.Cleanup(ForgetSecrets)
	RememberSecret("hunter2hunter2")
	cases := map[string]string{
		"failed with hunter2hunter2 now":             "hunter2hunter2",
		"Authorization: Bearer abcdef123456":         "abcdef123456",
		"GET https://u:topsecret@host/x":             "topsecret",
		"api_key=zzzz9999 rejected":                  "zzzz9999",
		"invalid key sk-proj-AbCdEf1234567890":       "AbCdEf1234567890",
		`{"token": "tok_live_12345"}`:                "tok_live_12345",
		"basic dXNlcjpwYXNzd29yZA== is not accepted": "dXNlcjpwYXNzd29yZA==",
	}
	for in, leaked := range cases {
		if out := Redact(in); strings.Contains(out, leaked) {
			t.Errorf("Redact(%q) = %q still has %q", in, out, leaked)
		}
	}
	if Redact("plain message") != "plain message" {
		t.Fatal("plain text changed")
	}
}

func TestErrTextUnreachableAndRedaction(t *testing.T) {
	got := ErrText("Could not save", errors.Join(ErrCoreUnreachable, errors.New("dial tcp")))
	if got != "Could not save: the Core is unreachable" {
		t.Fatalf("got %q", got)
	}
	got = ErrText("Could not save", errors.New("bad key abcdefgh12345678"), "abcdefgh12345678")
	if strings.Contains(got, "abcdefgh12345678") {
		t.Fatalf("leaked: %q", got)
	}
}
