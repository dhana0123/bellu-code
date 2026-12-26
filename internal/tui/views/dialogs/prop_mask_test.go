package dialogs

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 35: Masked credentials reveal at most four trailing characters
// **Validates: Requirements 11.12**
func TestPropMkMaskShape(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		s := rapid.StringN(0, 60, -1).Draw(t, "secret")
		m := Mask(s)
		sr, mr := []rune(s), []rune(m)
		if len(sr) != len(mr) || utf8.RuneCountInString(m) != utf8.RuneCountInString(s) {
			t.Fatalf("rune length changed: %q -> %q", s, m)
		}
		if len(sr) < 12 && m != strings.Repeat(Bullet, len(sr)) {
			t.Fatalf("short secret not fully masked: %q -> %q", s, m)
		}
		head := len(mr)
		if len(sr) >= 12 {
			head = len(mr) - 4
			if string(mr[head:]) != string(sr[head:]) {
				t.Fatalf("tail is not the last 4 characters: %q -> %q", s, m)
			}
		}
		if m != "" && string(mr[:head]) != strings.Repeat(Bullet, head) {
			t.Fatalf("non-bullet before tail: %q -> %q", s, m)
		}
	})
}

// Feature: bellu-code-tui, Property 35: Redact never leaves a remembered credential in text
// **Validates: Requirements 11.12**
func TestPropMkRedactRemembered(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		ForgetSecrets()
		defer ForgetSecrets()
		secret := rapid.StringMatching(`[A-Za-z0-9]{8,40}`).Draw(t, "secret")
		pre := rapid.StringMatching(`[a-z ]{0,20}`).Draw(t, "pre")
		post := rapid.StringMatching(`[a-z ]{0,20}`).Draw(t, "post")
		RememberSecret(secret)
		out := Redact(pre + secret + post + " again " + secret)
		if strings.Contains(out, secret) {
			t.Fatalf("secret survived: %q", out)
		}
	})
}
