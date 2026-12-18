package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Formatters is the formatters key. JSON false gives Enabled false; JSON
// true gives Enabled true and no entries; an object gives Enabled true and
// its entries in file order. Leaving the key out (a nil *Formatters) also
// means off. The value is replaced whole when layers merge, like websearch.
type Formatters struct {
	Enabled bool
	Entries []FormatterEntry
}

// FormatterEntry is one named item of the object form. It overrides the
// built-in of the same name, adds a new formatter, or with Disabled removes
// one.
type FormatterEntry struct {
	Name    string   `json:"-"`
	Command []string `json:"command,omitempty"`
	// omitzero: an empty list or map that was given is written back as given.
	Extensions  []string          `json:"extensions,omitzero"`
	Environment map[string]string `json:"environment,omitzero"`
	Disabled    *bool             `json:"disabled,omitempty"`
}

// replacedWhole marks types that Merge copies as one value.
func (Formatters) replacedWhole() {}

// JSONSchema is the whole schema of the value.
func (Formatters) JSONSchema() map[string]any {
	text := map[string]any{"type": "string", "minLength": 1}
	entry := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type": "array", "items": text, "minItems": 1,
				"description": "Command and arguments, run without a shell; $FILE is replaced by the absolute path of the changed file",
			},
			"extensions": map[string]any{
				"type": "array", "items": text,
				"description": "File name endings the formatter handles, for example .go",
			},
			"environment": map[string]any{
				"type": "object", "additionalProperties": map[string]any{"type": "string"},
				"description": "Variables added to the server environment",
			},
			"disabled": map[string]any{"type": "boolean", "description": "Remove this formatter, built-in or not"},
		},
		"additionalProperties": false,
	}
	return map[string]any{
		"oneOf": []any{
			map[string]any{"type": "boolean"},
			map[string]any{"type": "object", "additionalProperties": entry},
		},
	}
}

// MarshalJSON writes false, true, or the entries as an object in order.
func (f Formatters) MarshalJSON() ([]byte, error) {
	if !f.Enabled {
		return []byte("false"), nil
	}
	if f.Entries == nil {
		return []byte("true"), nil
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range f.Entries {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(e.Name)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads a boolean or an object of entries, keeping key order.
func (f *Formatters) UnmarshalJSON(data []byte) error {
	var on bool
	if err := json.Unmarshal(data, &on); err == nil {
		*f = Formatters{Enabled: on}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return fmt.Errorf("formatters must be true, false or an object of named formatters")
	}
	out := Formatters{Enabled: true, Entries: []FormatterEntry{}}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		name := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		var e FormatterEntry
		ed := json.NewDecoder(bytes.NewReader(raw))
		ed.DisallowUnknownFields()
		if err := ed.Decode(&e); err != nil {
			return fmt.Errorf("formatters.%s: %w", name, err)
		}
		if e.Command != nil && len(e.Command) == 0 {
			return fmt.Errorf("formatters.%s: command must not be empty", name)
		}
		e.Name = name
		if seen[name] {
			// A repeated key keeps the last value at the first position.
			for i := range out.Entries {
				if out.Entries[i].Name == name {
					out.Entries[i] = e
				}
			}
			continue
		}
		seen[name] = true
		out.Entries = append(out.Entries, e)
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return err
	}
	*f = out
	return nil
}

// FormattersOn reports whether the formatters key enables formatting.
func (c Config) FormattersOn() bool {
	return c.Formatters != nil && c.Formatters.Enabled
}
