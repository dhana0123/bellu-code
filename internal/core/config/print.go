package config

import (
	"bytes"
	"encoding/json"
)

// Print writes c as canonical Bellu_Config JSON: `$schema` first (always the
// Bellu schema URL), then keys in struct field order, map keys sorted, 2-space
// indent, LF line ends, a trailing newline, zero values omitted. Comments are
// not printed. Printing the result of parsing a printed document gives the
// same bytes (Requirement 6.6).
func Print(c Config) []byte {
	c.Schema = SchemaURL
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		// Config holds only JSON-representable values; a failure here is a
		// programming error (for example NaN in Options).
		panic("config: print: " + err.Error())
	}
	var out bytes.Buffer
	if err := json.Indent(&out, bytes.TrimRight(buf.Bytes(), "\n"), "", "  "); err != nil {
		panic("config: print: " + err.Error())
	}
	out.WriteByte('\n')
	return out.Bytes()
}
