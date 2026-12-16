// Command schemagen writes schema/config.schema.json (reflected from
// config.Config) and schema/theme.schema.json. Run it with `go generate`.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

const metaSchema = "https://json-schema.org/draft/2020-12/schema"

func main() {
	out := flag.String("out", "schema", "output folder")
	flag.Parse()
	files := map[string]map[string]any{
		"config.schema.json": ConfigSchema(),
		"theme.schema.json":  ThemeSchema(),
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}
	for name, doc := range files {
		b, err := Marshal(doc)
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			fatal(err)
		}
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "schemagen:", err)
	os.Exit(1)
}

// Marshal renders a schema document: sorted keys, 2-space indent, no HTML
// escaping, trailing newline.
func Marshal(doc map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ConfigSchema reflects config.Config.
func ConfigSchema() map[string]any {
	r := &reflector{defs: map[string]any{}}
	root := r.typeSchema(reflect.TypeOf(config.Config{}), true)
	root["$schema"] = metaSchema
	root["$id"] = config.SchemaURL
	root["title"] = "Bellu Code configuration"
	root["$defs"] = r.defs
	return root
}

type reflector struct {
	defs map[string]any
}

type schemaer interface{ JSONSchema() map[string]any }
type extender interface{ JSONSchemaExtend(map[string]any) }

func (r *reflector) typeSchema(t reflect.Type, inline bool) map[string]any {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if s, ok := reflect.Zero(t).Interface().(schemaer); ok {
		return s.JSONSchema()
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": r.typeSchema(t.Elem(), false)}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": r.typeSchema(t.Elem(), false)}
	case reflect.Struct:
		if inline {
			return r.structSchema(t)
		}
		name := t.Name()
		if _, ok := r.defs[name]; !ok {
			r.defs[name] = nil // reserve the name against recursion
			r.defs[name] = r.structSchema(t)
		}
		return map[string]any{"$ref": "#/$defs/" + name}
	}
	panic("schemagen: unsupported type " + t.String())
}

func (r *reflector) structSchema(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []any
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" || !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		s := r.typeSchema(f.Type, false)
		opts := parseTag(f.Tag.Get("jsonschema"))
		if _, ok := opts["required"]; ok {
			required = append(required, name)
		}
		applyTag(s, opts, name)
		if d := f.Tag.Get("description"); d != "" {
			s["description"] = d
		}
		props[name] = s
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	if e, ok := reflect.Zero(t).Interface().(extender); ok {
		e.JSONSchemaExtend(s)
	}
	return s
}

func parseTag(tag string) map[string]string {
	out := map[string]string{}
	if tag == "" {
		return out
	}
	for _, part := range strings.Split(tag, ";") {
		k, v, _ := strings.Cut(part, "=")
		out[k] = v
	}
	return out
}

func applyTag(s map[string]any, opts map[string]string, field string) {
	typ, _ := s["type"].(string)
	num := func(v string) any {
		if i, err := strconv.ParseInt(v, 10, 64); err == nil {
			return i
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			panic(fmt.Sprintf("schemagen: field %s: bad number %q", field, v))
		}
		return f
	}
	for k, v := range opts {
		switch k {
		case "required":
		case "minimum", "maximum", "minLength", "minItems":
			s[k] = num(v)
		case "pattern":
			s[k] = v
		case "enum":
			var vals []any
			for _, e := range strings.Split(v, "|") {
				vals = append(vals, e)
			}
			s["enum"] = vals
		case "default":
			switch typ {
			case "integer", "number":
				s[k] = num(v)
			case "boolean":
				s[k] = v == "true"
			default:
				s[k] = v
			}
		default:
			panic(fmt.Sprintf("schemagen: field %s: unknown jsonschema key %q", field, k))
		}
	}
}

// ThemeSchema is the theme file schema. Fields follow the Reference_Repo
// desktop theme schema; the id is a Bellu URL.
func ThemeSchema() map[string]any {
	hexPattern := "^#([0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$"
	hex := func(desc string) map[string]any {
		return map[string]any{"$ref": "#/$defs/HexColor", "description": desc}
	}
	obj := func(desc string, required []any, props map[string]any) map[string]any {
		m := map[string]any{
			"type": "object", "description": desc,
			"additionalProperties": false, "properties": props,
		}
		if required != nil {
			m["required"] = required
		}
		return m
	}
	seeds := obj("The legacy semantic seed set used to generate a theme",
		[]any{"neutral", "primary", "success", "warning", "error", "info", "interactive", "diffAdd", "diffDelete"},
		map[string]any{
			"neutral":     hex("Base neutral color for generating the gray scale"),
			"primary":     hex("Primary brand/accent color"),
			"success":     hex("Success state color"),
			"warning":     hex("Warning state color"),
			"error":       hex("Error or critical state color"),
			"info":        hex("Informational state color"),
			"interactive": hex("Interactive element color (links, buttons)"),
			"diffAdd":     hex("Color for diff additions"),
			"diffDelete":  hex("Color for diff deletions"),
		})
	palette := obj("A compact semantic palette used to derive the full theme programmatically",
		[]any{"neutral", "ink", "primary", "success", "warning", "error", "info"},
		map[string]any{
			"neutral":     hex("Base neutral color for generating the gray scale"),
			"ink":         hex("Foreground or chrome color used to derive text and border tones"),
			"primary":     hex("Primary brand color"),
			"success":     hex("Success state color"),
			"warning":     hex("Warning state color"),
			"error":       hex("Error or critical state color"),
			"info":        hex("Informational state color"),
			"accent":      hex("Optional extra accent for syntax and rich content"),
			"interactive": hex("Optional interactive color; falls back to primary"),
			"diffAdd":     hex("Optional diff-add seed; falls back to a softened success color"),
			"diffDelete":  hex("Optional diff-delete seed; falls back to error"),
		})
	variant := map[string]any{
		"type":        "object",
		"description": "A theme variant (light or dark) with either a compact palette or legacy seeds and optional overrides",
		"oneOf":       []any{map[string]any{"required": []any{"seeds"}}, map[string]any{"required": []any{"palette"}}},
		"properties": map[string]any{
			"seeds":   map[string]any{"$ref": "#/$defs/ThemeSeedColors", "description": "Legacy seed colors used to generate the full palette"},
			"palette": map[string]any{"$ref": "#/$defs/ThemePaletteColors", "description": "Compact palette used to derive the full token set"},
			"overrides": map[string]any{
				"type":                 "object",
				"description":          "Direct overrides for any CSS variable (without the -- prefix)",
				"additionalProperties": map[string]any{"$ref": "#/$defs/ColorValue"},
			},
			"v2Overrides": map[string]any{
				"type":                 "object",
				"description":          "Direct overrides for any v2 CSS variable (without the -- prefix)",
				"additionalProperties": map[string]any{"type": "string"},
			},
		},
		"additionalProperties": false,
	}
	return map[string]any{
		"$schema":     metaSchema,
		"$id":         config.ThemeSchemaURL,
		"title":       "Bellu Code theme",
		"description": "A theme definition for Bellu Code",
		"type":        "object",
		"required":    []any{"name", "id", "light", "dark"},
		"properties": map[string]any{
			"$schema": map[string]any{"type": "string", "description": "JSON Schema reference"},
			"name":    map[string]any{"type": "string", "description": "Human-readable theme name"},
			"id":      map[string]any{"type": "string", "description": "Unique theme identifier (slug)", "pattern": "^[a-z0-9-]+$"},
			"light":   map[string]any{"$ref": "#/$defs/ThemeVariant", "description": "Light mode color variant"},
			"dark":    map[string]any{"$ref": "#/$defs/ThemeVariant", "description": "Dark mode color variant"},
		},
		"additionalProperties": false,
		"$defs": map[string]any{
			"HexColor": map[string]any{
				"type": "string", "pattern": hexPattern,
				"description": "A hex color like #fff, #ffff, #ffffff or #ffffffff",
			},
			"ColorValue": map[string]any{
				"type":        "string",
				"pattern":     "^(#([0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})|var\\(--[a-z0-9-]+\\))$",
				"description": "A hex color or a CSS variable reference",
			},
			"ThemeSeedColors":    seeds,
			"ThemePaletteColors": palette,
			"ThemeVariant":       variant,
		},
	}
}
