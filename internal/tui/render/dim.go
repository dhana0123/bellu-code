package render

import "strings"

// Dim draws s with the faint attribute. Resets inside s keep the rest of the
// line faint. A line without text is returned as it is.
func Dim(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m\x1b[2m")
	return "\x1b[2m" + s + "\x1b[22m"
}
