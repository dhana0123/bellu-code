package dialogs

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Bullet is the character that stands for a hidden credential character.
const Bullet = "•"

// revealMin is the shortest credential of which the last characters are
// shown. A shorter one is masked completely, so that a masked value never
// gives away a large part of the secret.
const revealMin = 12

// revealTail is the most characters of a credential a masked value shows.
const revealTail = 4

// Mask returns the display form of a credential: bullets for every character
// except at most the last 4, which are shown only when the credential is long
// enough that they are a small part of it (Requirement 11.12).
func Mask(secret string) string {
	r := []rune(secret)
	if len(r) == 0 {
		return ""
	}
	shown := 0
	if len(r) >= revealMin {
		shown = revealTail
	}
	return strings.Repeat(Bullet, len(r)-shown) + string(r[len(r)-shown:])
}

// ---- Redact ----

var (
	secretsMu sync.Mutex
	secrets   = map[string]struct{}{}
)

// RememberSecret records a credential so that Redact removes it from every
// text it later sees, including text produced by code that does not know the
// credential. The empty string is ignored.
func RememberSecret(secret string) {
	if secret == "" {
		return
	}
	secretsMu.Lock()
	secrets[secret] = struct{}{}
	secretsMu.Unlock()
}

// ForgetSecrets drops every remembered credential.
func ForgetSecrets() {
	secretsMu.Lock()
	secrets = map[string]struct{}{}
	secretsMu.Unlock()
}

var redactPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{6,}`), "$1 " + Bullet + Bullet + Bullet + Bullet},
	{regexp.MustCompile(`(?i)\b((?:api[_-]?key|access[_-]?token|refresh[_-]?token|token|secret|password|passwd|authorization)["']?\s*[=:]\s*["']?)[^\s"'&,;]{4,}`), "$1" + Bullet + Bullet + Bullet + Bullet},
	{regexp.MustCompile(`(?i)(://[^/\s:@]*:)[^/\s@]+@`), "${1}" + Bullet + Bullet + Bullet + Bullet + "@"},
	{regexp.MustCompile(`\b(?:sk|pk|rk|ghp|gho|xox[abp])[-_][A-Za-z0-9_-]{8,}`), Bullet + Bullet + Bullet + Bullet},
}

// Redact removes credentials from text that is shown to the user or written to
// a log (Requirement 11.12). It replaces every value in extra and every
// remembered credential with its Mask, and also masks bearer and basic
// authorization values, key=value pairs that name a credential, URL
// passwords and common API key shapes. Every error text, log line and
// Timeline text of the terminal UI passes through it.
func Redact(text string, extra ...string) string {
	if text == "" {
		return text
	}
	list := make([]string, 0, len(extra)+4)
	for _, s := range extra {
		if s != "" {
			list = append(list, s)
		}
	}
	secretsMu.Lock()
	for s := range secrets {
		list = append(list, s)
	}
	secretsMu.Unlock()
	// Longest first, so a credential that contains another is replaced whole.
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	for _, s := range list {
		text = strings.ReplaceAll(text, s, Mask(s))
	}
	for _, p := range redactPatterns {
		text = p.re.ReplaceAllString(text, p.repl)
	}
	return text
}
