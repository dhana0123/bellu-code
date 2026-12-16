package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// schema is one JSON Schema object of the document.
type schema = map[string]any

// pointerError names the first bad entry of the input by JSON pointer.
type pointerError struct {
	ptr string
	msg string
}

func (e *pointerError) Error() string {
	p := e.ptr
	if p == "" {
		p = "(document root)"
	}
	return p + ": " + e.msg
}

func fail(ptr []string, format string, args ...any) error {
	var b strings.Builder
	for _, p := range ptr {
		b.WriteByte('/')
		b.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(p))
	}
	return &pointerError{ptr: b.String(), msg: fmt.Sprintf(format, args...)}
}

func with(ptr []string, more ...string) []string {
	out := make([]string, 0, len(ptr)+len(more))
	out = append(out, ptr...)
	return append(out, more...)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

const refPrefix = "#/components/schemas/"

// annotation keywords carry no validation meaning and are not emitted into
// the decoders.
var annotations = map[string]bool{
	"description": true, "title": true, "default": true, "examples": true,
	"deprecated": true, "$comment": true, "readOnly": true, "writeOnly": true,
	"format": true, "contentMediaType": true, "$schema": true,
}

var numericKeywords = map[string]bool{
	"minimum": true, "maximum": true, "minLength": true, "maxLength": true,
	"minItems": true, "maxItems": true, "minProperties": true,
}

var jsonTypes = map[string]bool{
	"string": true, "number": true, "integer": true, "boolean": true,
	"null": true, "array": true, "object": true,
}

// api is the parsed and checked input.
type api struct {
	schemas map[string]schema
	names   []string          // sorted schema names
	tsName  map[string]string // schema name -> TypeScript name
	ops     []*operation      // sorted by operation id
}

type param struct {
	name     string
	in       string
	required bool
	schema   schema
}

type operation struct {
	id, method, path string
	pathParams       []param // in order of appearance in the path
	query            []param
	body             schema
	bodyRequired     bool
	resp             schema // nil: no content
	stream           bool
}

func asObj(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

// parse decodes and checks the OpenAPI document. The first bad entry, in the
// order components.schemas (by name) then paths (by path, method), is
// reported by JSON pointer.
func parse(raw []byte) (*api, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fail(nil, "invalid JSON: %v", err)
	}
	if v, _ := doc["openapi"].(string); !strings.HasPrefix(v, "3.1") {
		return nil, fail([]string{"openapi"}, "expected an OpenAPI 3.1 document")
	}
	a := &api{schemas: map[string]schema{}, tsName: map[string]string{}}
	comps, _ := asObj(doc["components"])
	if rawSchemas, ok := comps["schemas"]; ok {
		m, ok := asObj(rawSchemas)
		if !ok {
			return nil, fail([]string{"components", "schemas"}, "expected an object")
		}
		for name, v := range m {
			s, ok := asObj(v)
			if !ok {
				return nil, fail([]string{"components", "schemas", name}, "schema must be an object")
			}
			a.schemas[name] = s
		}
	}
	a.names = sortedKeys(a.schemas)
	taken := map[string]string{}
	for _, name := range a.names {
		id, ok := tsIdent(name)
		if !ok {
			return nil, fail([]string{"components", "schemas", name}, "cannot derive a TypeScript name from %q", name)
		}
		if other, dup := taken[id]; dup {
			return nil, fail([]string{"components", "schemas", name}, "TypeScript name %s collides with schema %q", id, other)
		}
		taken[id] = name
		a.tsName[name] = id
	}
	for _, name := range a.names {
		if err := a.checkSchema(a.schemas[name], []string{"components", "schemas", name}); err != nil {
			return nil, err
		}
	}
	paths, _ := asObj(doc["paths"])
	ids := map[string]string{}
	for _, p := range sortedKeys(paths) {
		item, ok := asObj(paths[p])
		if !ok {
			return nil, fail([]string{"paths", p}, "path item must be an object")
		}
		for _, k := range sortedKeys(item) {
			switch k {
			case "get", "put", "post", "delete", "patch":
				op, err := a.parseOp(p, k, item[k])
				if err != nil {
					return nil, err
				}
				if prev, dup := ids[op.id]; dup {
					return nil, fail([]string{"paths", p, k, "operationId"}, "duplicate operationId %q (also at %s)", op.id, prev)
				}
				ids[op.id] = p + " " + k
				a.ops = append(a.ops, op)
			case "summary", "description":
			default:
				return nil, fail([]string{"paths", p, k}, "unsupported path item key %q", k)
			}
		}
	}
	sort.Slice(a.ops, func(i, j int) bool { return a.ops[i].id < a.ops[j].id })
	if err := checkOpTree(a.ops); err != nil {
		return nil, err
	}
	return a, nil
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// tsIdent turns a schema name such as "Graph.Entity" into GraphEntity.
func tsIdent(name string) (string, bool) {
	var b strings.Builder
	up := true
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			if up && r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			b.WriteRune(r)
			up = false
		default:
			up = true
		}
	}
	s := b.String()
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		return "", false
	}
	return s, true
}

func (a *api) checkSchema(s schema, ptr []string) error {
	for _, k := range sortedKeys(s) {
		v := s[k]
		at := with(ptr, k)
		switch {
		case annotations[k]:
		case numericKeywords[k]:
			if _, ok := v.(json.Number); !ok {
				return fail(at, "expected a number")
			}
		case k == "type":
			var ts []any
			switch t := v.(type) {
			case string:
				ts = []any{t}
			case []any:
				ts = t
			}
			if len(ts) == 0 {
				return fail(at, "expected a type name or a non-empty list of type names")
			}
			for _, t := range ts {
				if name, ok := t.(string); !ok || !jsonTypes[name] {
					return fail(at, "unsupported type %v", t)
				}
			}
		case k == "properties":
			m, ok := asObj(v)
			if !ok {
				return fail(at, "expected an object")
			}
			for _, name := range sortedKeys(m) {
				if err := a.checkSub(m[name], with(at, name)); err != nil {
					return err
				}
			}
		case k == "required":
			list, ok := v.([]any)
			if !ok {
				return fail(at, "expected a list of property names")
			}
			for i, r := range list {
				if _, ok := r.(string); !ok {
					return fail(with(at, fmt.Sprint(i)), "expected a property name")
				}
			}
		case k == "additionalProperties":
			if _, ok := v.(bool); !ok {
				if err := a.checkSub(v, at); err != nil {
					return err
				}
			}
		case k == "items", k == "if", k == "then", k == "contentSchema":
			if err := a.checkSub(v, at); err != nil {
				return err
			}
		case k == "enum":
			if list, ok := v.([]any); !ok || len(list) == 0 {
				return fail(at, "expected a non-empty list")
			}
		case k == "const":
		case k == "pattern":
			if _, ok := v.(string); !ok {
				return fail(at, "expected a string")
			}
		case k == "$ref":
			ref, _ := v.(string)
			name := strings.TrimPrefix(ref, refPrefix)
			if !strings.HasPrefix(ref, refPrefix) {
				return fail(at, "unknown reference %q", ref)
			}
			if _, ok := a.schemas[name]; !ok {
				return fail(at, "unknown reference %q", ref)
			}
		case k == "anyOf", k == "oneOf", k == "allOf":
			list, ok := v.([]any)
			if !ok || len(list) == 0 {
				return fail(at, "expected a non-empty list of schemas")
			}
			for i, m := range list {
				if err := a.checkSub(m, with(at, fmt.Sprint(i))); err != nil {
					return err
				}
			}
		case k == "discriminator":
			d, ok := asObj(v)
			if !ok {
				return fail(at, "expected an object")
			}
			if p, _ := d["propertyName"].(string); p == "" {
				return fail(with(at, "propertyName"), "expected a property name")
			}
			mapping, _ := asObj(d["mapping"])
			for _, tag := range sortedKeys(mapping) {
				ref, _ := mapping[tag].(string)
				if _, ok := a.schemas[strings.TrimPrefix(ref, refPrefix)]; !ok || !strings.HasPrefix(ref, refPrefix) {
					return fail(with(at, "mapping", tag), "unknown reference %q", ref)
				}
			}
		default:
			return fail(at, "unsupported schema keyword %q", k)
		}
	}
	return nil
}

func (a *api) checkSub(v any, ptr []string) error {
	s, ok := asObj(v)
	if !ok {
		return fail(ptr, "schema must be an object")
	}
	return a.checkSchema(s, ptr)
}

var pathParamRe = regexp.MustCompile(`\{([^{}]+)\}`)

func (a *api) parseOp(path, method string, v any) (*operation, error) {
	base := []string{"paths", path, method}
	o, ok := asObj(v)
	if !ok {
		return nil, fail(base, "operation must be an object")
	}
	id, _ := o["operationId"].(string)
	if id == "" {
		return nil, fail(with(base, "operationId"), "operationId is required")
	}
	for _, seg := range strings.Split(id, ".") {
		if !identRe.MatchString(seg) {
			return nil, fail(with(base, "operationId"), "operationId segment %q is not an identifier", seg)
		}
	}
	op := &operation{id: id, method: strings.ToUpper(method), path: path}

	declared := map[string]param{}
	if list, ok := o["parameters"].([]any); ok {
		for i, raw := range list {
			at := with(base, "parameters", fmt.Sprint(i))
			m, ok := asObj(raw)
			if !ok {
				return nil, fail(at, "parameter must be an object")
			}
			if _, isRef := m["$ref"]; isRef {
				return nil, fail(with(at, "$ref"), "parameter references are not supported")
			}
			name, _ := m["name"].(string)
			in, _ := m["in"].(string)
			if name == "" {
				return nil, fail(with(at, "name"), "parameter name is required")
			}
			if in != "path" && in != "query" {
				continue // header and cookie parameters belong to the runtime
			}
			sc, ok := asObj(m["schema"])
			if !ok {
				return nil, fail(with(at, "schema"), "parameter schema is required")
			}
			if err := a.checkSchema(sc, with(at, "schema")); err != nil {
				return nil, err
			}
			req, _ := m["required"].(bool)
			p := param{name: name, in: in, required: req || in == "path", schema: sc}
			if _, dup := declared[in+":"+name]; dup {
				return nil, fail(at, "duplicate %s parameter %q", in, name)
			}
			declared[in+":"+name] = p
			if in == "query" {
				op.query = append(op.query, p)
			}
		}
	}
	used := map[string]bool{}
	for _, m := range pathParamRe.FindAllStringSubmatch(path, -1) {
		p, ok := declared["path:"+m[1]]
		if !ok {
			return nil, fail(with(base, "parameters"), "path parameter {%s} is not declared", m[1])
		}
		used[m[1]] = true
		op.pathParams = append(op.pathParams, p)
	}
	for _, key := range sortedKeys(declared) {
		if p := declared[key]; p.in == "path" && !used[p.name] {
			return nil, fail(with(base, "parameters"), "path parameter %q does not appear in the path", p.name)
		}
	}

	if rb, ok := o["requestBody"]; ok {
		at := with(base, "requestBody")
		m, ok := asObj(rb)
		if !ok {
			return nil, fail(at, "request body must be an object")
		}
		sc, err := a.jsonContent(m, at)
		if err != nil {
			return nil, err
		}
		if sc == nil {
			return nil, fail(with(at, "content", "application/json"), "a request body needs an application/json schema")
		}
		op.body = sc
		op.bodyRequired, _ = m["required"].(bool)
	}

	responses, _ := asObj(o["responses"])
	success := ""
	for _, status := range sortedKeys(responses) {
		at := with(base, "responses", status)
		m, ok := asObj(responses[status])
		if !ok {
			return nil, fail(at, "response must be an object")
		}
		if len(status) == 3 && status[0] == '2' && success == "" {
			success = status
		}
		content, _ := asObj(m["content"])
		for _, ct := range sortedKeys(content) {
			media, ok := asObj(content[ct])
			if !ok {
				return nil, fail(with(at, "content", ct), "media type must be an object")
			}
			if sc, ok := media["schema"]; ok {
				if err := a.checkSub(sc, with(at, "content", ct, "schema")); err != nil {
					return nil, err
				}
			}
		}
	}
	if success != "" {
		at := with(base, "responses", success)
		m, _ := asObj(responses[success])
		content, _ := asObj(m["content"])
		switch {
		case len(content) == 0:
		case content["application/json"] != nil:
			sc, err := a.jsonContent(m, at)
			if err != nil {
				return nil, err
			}
			op.resp = sc
		case content["text/event-stream"] != nil:
			media, _ := asObj(content["text/event-stream"])
			sc, ok := asObj(media["schema"])
			if !ok {
				return nil, fail(with(at, "content", "text/event-stream"), "an event stream needs a schema")
			}
			op.resp, op.stream = sc, true
		default:
			return nil, fail(with(at, "content"), "unsupported media type %q", sortedKeys(content)[0])
		}
	}
	return op, nil
}

// jsonContent returns the application/json schema of a request or response
// object, or nil when there is none. Other media types are rejected.
func (a *api) jsonContent(m map[string]any, at []string) (schema, error) {
	content, _ := asObj(m["content"])
	if len(content) == 0 {
		return nil, nil
	}
	for _, ct := range sortedKeys(content) {
		if ct != "application/json" {
			return nil, fail(with(at, "content", ct), "unsupported media type %q", ct)
		}
	}
	media, _ := asObj(content["application/json"])
	sc, ok := asObj(media["schema"])
	if !ok {
		return nil, fail(with(at, "content", "application/json", "schema"), "schema is required")
	}
	if err := a.checkSchema(sc, with(at, "content", "application/json", "schema")); err != nil {
		return nil, err
	}
	return sc, nil
}

// checkOpTree rejects operation ids where one id is a prefix group of another
// ("a" and "a.b"), which the nested client cannot express.
func checkOpTree(ops []*operation) error {
	ids := map[string]bool{}
	for _, op := range ops {
		ids[op.id] = true
	}
	for _, op := range ops {
		parts := strings.Split(op.id, ".")
		for i := 1; i < len(parts); i++ {
			if ids[strings.Join(parts[:i], ".")] {
				return fail([]string{"paths", op.path, strings.ToLower(op.method), "operationId"},
					"operationId %q is also a group of %q", strings.Join(parts[:i], "."), op.id)
			}
		}
	}
	return nil
}
