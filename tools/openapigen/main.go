// Command openapigen writes the API_Contract, api/openapi.json, from the Go
// declarations of the core operations (internal/core/httpapi) merged with the
// bellud operations of internal/openapi/gocontract.json.
//
// Usage: go run ./tools/openapigen [-o api/openapi.json] [-check]
//
// The document is OpenAPI 3.1 with JSON Schema 2020-12 schemas. Operations and
// schemas are sorted, indentation is two spaces and nothing depends on time,
// so two runs give identical bytes. -check compares the file with a fresh
// build and exits 1 when they differ.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	gschema "github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/openapi"
	"github.com/dhana0123/bellu-code/schema"
)

func main() {
	out := flag.String("o", "api/openapi.json", "output file")
	check := flag.Bool("check", false, "compare the output file with a fresh build instead of writing")
	flag.Parse()
	doc, err := Build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapigen:", err)
		os.Exit(1)
	}
	if *check {
		cur, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(cur, doc) {
			fmt.Fprintf(os.Stderr, "openapigen: %s is out of date; run go run ./tools/openapigen\n", *out)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*out, doc, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "openapigen:", err)
		os.Exit(1)
	}
}

// Build returns the document bytes for the registered core operations.
func Build() ([]byte, error) {
	return BuildFrom(httpapi.Ops(), httpapi.EventPayloads())
}

const refPrefix = "#/components/schemas/"

// markerPrefix tags the placeholder schema of a type that becomes a component.
const markerPrefix = "\x00ref:"

var rawMessage = reflect.TypeOf(json.RawMessage(nil))

// genericNames are bare type names too vague to be component names.
var genericNames = map[string]bool{"Request": true, "Status": true, "Error": true, "Result": true, "Info": true}

type builder struct {
	names   map[reflect.Type]string // hoisted types and their component names
	markers map[reflect.Type]*gschema.Schema
	comps   map[string]map[string]any
	custom  map[reflect.Type]bool // types whose component comes from elsewhere
}

var configType = reflect.TypeOf(config.Config{})

// addConfig registers the Bellu_Config schema (schema/config.schema.json) as
// component Config, and each of its $defs as Config<Name>.
func (b *builder) addConfig() error {
	var doc map[string]any
	if err := json.Unmarshal(schema.Config, &doc); err != nil {
		return err
	}
	rewrite := func(v any) any { return v }
	rewrite = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if r, ok := e.(string); ok && k == "$ref" && strings.HasPrefix(r, "#/$defs/") {
					x[k] = refPrefix + "Config" + strings.TrimPrefix(r, "#/$defs/")
					continue
				}
				x[k] = rewrite(e)
			}
		case []any:
			for i, e := range x {
				x[i] = rewrite(e)
			}
		}
		return v
	}
	defs, _ := doc["$defs"].(map[string]any)
	for name, d := range defs {
		if err := b.put("Config"+name, rewrite(d).(map[string]any)); err != nil {
			return err
		}
	}
	for _, k := range []string{"$defs", "$id", "$schema", "title"} {
		delete(doc, k)
	}
	if err := b.put("Config", rewrite(doc).(map[string]any)); err != nil {
		return err
	}
	return b.omitConfig()
}

// omitConfig applies the omitempty rules of the Go config types to the Config
// components. The published schema/config.schema.json validates what users
// write and stays as it is; only the contract copy follows what Go encodes.
func (b *builder) omitConfig() error {
	refs := map[string]*gschema.Schema{}
	for name, m := range b.comps {
		if name != "Config" && !strings.HasPrefix(name, "Config") {
			continue
		}
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		var s gschema.Schema
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("component %s: %w", name, err)
		}
		refs[refPrefix+name] = &s
	}
	o := &omitter{refs: refs, done: map[string]bool{refPrefix + "Config": true}}
	if err := o.walk(configType, refs[refPrefix+"Config"]); err != nil {
		return err
	}
	for ref, s := range refs {
		m, err := toMap(s)
		if err != nil {
			return err
		}
		b.comps[strings.TrimPrefix(ref, refPrefix)] = m
	}
	return nil
}

// BuildFrom builds the document for ops and the event payloads.
func BuildFrom(ops []contract.Op, payloads map[string]any) ([]byte, error) {
	if err := contract.ValidateTable(ops); err != nil {
		return nil, err
	}
	b := &builder{comps: map[string]map[string]any{}, custom: map[reflect.Type]bool{configType: true}}
	if err := b.addConfig(); err != nil {
		return nil, err
	}

	// Collect every type the document mentions.
	var roots []reflect.Type
	add := func(v any) {
		if v != nil {
			roots = append(roots, reflect.TypeOf(v))
		}
	}
	add(httpapi.ErrorBody{})
	for _, op := range ops {
		add(op.Request)
		add(op.Query)
		for _, v := range op.Response {
			add(v)
		}
	}
	types := make([]string, 0, len(payloads))
	for t := range payloads {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		add(payloads[t])
	}
	if err := b.nameTypes(roots); err != nil {
		return nil, err
	}

	paths := map[string]any{}
	for _, op := range ops {
		item, _ := paths[op.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[op.Path] = item
		}
		o, err := b.operation(op)
		if err != nil {
			return nil, err
		}
		item[strings.ToLower(op.Method)] = o
	}

	if err := b.event(types, payloads); err != nil {
		return nil, err
	}
	// Component schemas of types only reached through other schemas.
	for t, name := range b.names {
		if _, done := b.comps[name]; !done && !b.custom[t] {
			s, err := b.schema(t, nil)
			if err != nil {
				return nil, err
			}
			if err := b.put(name, s); err != nil {
				return nil, err
			}
		}
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Bellu Code API",
			"version":     "0.1.0",
			"description": "HTTP API of the Bellu server: sessions, config, providers, events and the security routes.",
		},
		"paths": paths,
	}
	schemas := map[string]any{}
	for k, v := range b.comps {
		schemas[k] = v
	}
	doc["components"] = map[string]any{"schemas": schemas}
	if err := mergeBellud(doc); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// mergeBellud adds the bellud operations and schemas unchanged. Only the info
// block is replaced.
func mergeBellud(doc map[string]any) error {
	raw, err := openapi.Merge(nil, nil)
	if err != nil {
		return err
	}
	var g map[string]any
	if err := json.Unmarshal(raw, &g); err != nil {
		return err
	}
	paths := doc["paths"].(map[string]any)
	gp, _ := g["paths"].(map[string]any)
	for p, v := range gp {
		item, _ := v.(map[string]any)
		dst, _ := paths[p].(map[string]any)
		if dst == nil {
			dst = map[string]any{}
			paths[p] = dst
		}
		for m, op := range item {
			if _, dup := dst[m]; dup {
				return fmt.Errorf("operation %s %s is declared by both the core table and bellud", strings.ToUpper(m), p)
			}
			dst[m] = op
		}
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	gc, _ := g["components"].(map[string]any)
	gs, _ := gc["schemas"].(map[string]any)
	for name, s := range gs {
		if _, dup := schemas[name]; dup {
			return fmt.Errorf("schema %q is declared by both the core table and bellud", name)
		}
		schemas[name] = s
	}
	return nil
}

// ---- type discovery and naming ----

func hoistable(t reflect.Type) bool {
	if t.Kind() != reflect.Struct || t.Name() == "" || t.PkgPath() == "" || t == reflect.TypeOf(time.Time{}) {
		return false
	}
	for _, m := range []reflect.Type{reflect.TypeOf((*json.Marshaler)(nil)).Elem(), reflect.TypeOf((*interface{ MarshalText() ([]byte, error) })(nil)).Elem()} {
		if t.Implements(m) || reflect.PointerTo(t).Implements(m) {
			return false
		}
	}
	return true
}

// nameTypes finds every named struct reachable from roots and assigns the
// component names. Embedded structs are inlined into their parent, so they
// get no component.
func (b *builder) nameTypes(roots []reflect.Type) error {
	seen := map[reflect.Type]bool{}
	embedded := map[reflect.Type]bool{}
	var all []reflect.Type
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			walk(t.Elem())
		case reflect.Struct:
			if seen[t] {
				return
			}
			seen[t] = true
			if hoistable(t) {
				all = append(all, t)
			}
			if b.custom[t] {
				return
			}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if !f.IsExported() && !f.Anonymous || f.Tag.Get("json") == "-" {
					continue
				}
				if f.Anonymous {
					ft := f.Type
					for ft.Kind() == reflect.Pointer {
						ft = ft.Elem()
					}
					embedded[ft] = true
				}
				walk(f.Type)
			}
		}
	}
	for _, r := range roots {
		walk(r)
	}
	var hoisted []reflect.Type
	for _, t := range all {
		if !embedded[t] {
			hoisted = append(hoisted, t)
		}
	}
	base := map[reflect.Type]string{}
	count := map[string]int{}
	for _, t := range hoisted {
		n := componentName(qualify(pkgBase(t.PkgPath()), t.Name()))
		base[t] = n
		count[n]++
	}
	b.names = map[reflect.Type]string{}
	used := map[string]reflect.Type{}
	for _, t := range hoisted {
		n := base[t]
		if count[n] > 1 || genericNames[n] {
			n = pkgTitle(t) + n
		}
		if o, dup := used[n]; dup {
			return fmt.Errorf("component name %q is used by %s and %s", n, o, t)
		}
		used[n] = t
		b.names[t] = n
	}
	b.markers = map[reflect.Type]*gschema.Schema{rawMessage: {}}
	for t, n := range b.names {
		b.markers[t] = &gschema.Schema{Type: "object", Title: markerPrefix + n}
	}
	return nil
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]+`)

// qualifiedPkgs are packages whose type names are too short to stand alone.
var qualifiedPkgs = map[string]bool{"permission": true, "mcp": true, "config": true}

func qualify(pkg, name string) string {
	if qualifiedPkgs[pkg] && !strings.HasPrefix(name, title(pkg)) {
		return title(pkg) + name
	}
	return name
}

func pkgBase(path string) string {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[i+1:]
	}
	return path
}

// componentName turns a type name such as
// "DataList[github.com/x/session.Session]" into "DataListSession".
func componentName(name string) string {
	i := strings.IndexByte(name, '[')
	if i < 0 {
		return name
	}
	out := name[:i]
	for _, arg := range strings.Split(strings.TrimSuffix(name[i+1:], "]"), ",") {
		arg = strings.TrimLeft(arg, "[]*")
		pkg := ""
		if j := strings.LastIndexByte(arg, '.'); j >= 0 {
			pkg, arg = pkgBase(arg[:j]), arg[j+1:]
		}
		out += title(nonAlnum.ReplaceAllString(qualify(pkg, arg), ""))
	}
	return out
}

func pkgTitle(t reflect.Type) string {
	p := t.PkgPath()
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return title(nonAlnum.ReplaceAllString(p, ""))
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ---- schemas ----

// schema returns the JSON Schema of t with nested components as $ref. except
// is a type whose own schema is wanted (not a reference).
func (b *builder) schema(t reflect.Type, refine func(*gschema.Schema)) (map[string]any, error) {
	ts := make(map[reflect.Type]*gschema.Schema, len(b.markers))
	for k, v := range b.markers {
		ts[k] = v
	}
	base := t
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	delete(ts, base)
	s, err := gschema.ForType(t, &gschema.ForOptions{TypeSchemas: ts})
	if err != nil {
		return nil, err
	}
	if err := omitEmpty(t, s); err != nil {
		return nil, err
	}
	if refine != nil {
		refine(s)
	}
	return toMap(s)
}

func toMap(s *gschema.Schema) (map[string]any, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	m, ok := resolve(v).(map[string]any)
	if !ok { // "true" schema
		return map[string]any{}, nil
	}
	return m, nil
}

// resolve replaces marker schemas by $ref.
func resolve(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if t, _ := x["title"].(string); strings.HasPrefix(t, markerPrefix) {
			ref := map[string]any{"$ref": refPrefix + strings.TrimPrefix(t, markerPrefix)}
			if d, ok := x["description"]; ok {
				ref["description"] = d
			}
			if types, ok := x["type"].([]any); ok && containsNull(types) {
				return map[string]any{"anyOf": []any{ref, map[string]any{"type": "null"}}}
			}
			return ref
		}
		for k, e := range x {
			x[k] = resolve(e)
		}
		if props, ok := x["properties"].(map[string]any); ok {
			for k, e := range props {
				if e == true {
					props[k] = map[string]any{}
				}
			}
		}
		if x["additionalProperties"] == true {
			x["additionalProperties"] = map[string]any{}
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = resolve(e)
		}
		return x
	}
	return v
}

func containsNull(types []any) bool {
	for _, t := range types {
		if t == "null" {
			return true
		}
	}
	return false
}

// put registers a component; a second registration must be identical.
func (b *builder) put(name string, s map[string]any) error {
	if old, ok := b.comps[name]; ok {
		if !reflect.DeepEqual(old, s) {
			return fmt.Errorf("schema %q is declared twice with different content (conflicting Refine?)", name)
		}
		return nil
	}
	b.comps[name] = s
	return nil
}

// ref returns the schema to place at a use site of a value of type t: a
// $ref for a component type, an inline schema otherwise. refine applies to
// the type's own schema.
func (b *builder) ref(t reflect.Type, refine func(*gschema.Schema)) (map[string]any, error) {
	if b.custom[deref(t)] {
		return map[string]any{"$ref": refPrefix + b.names[deref(t)]}, nil
	}
	s, err := b.schema(t, refine)
	if err != nil {
		return nil, err
	}
	base := t
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	name, ok := b.names[base]
	if !ok {
		return s, nil
	}
	if err := b.put(name, s); err != nil {
		return nil, err
	}
	return map[string]any{"$ref": refPrefix + name}, nil
}

// ---- operations ----

var pathParam = regexp.MustCompile(`\{([^}/]+)\}`)

func (b *builder) operation(op contract.Op) (map[string]any, error) {
	o := map[string]any{"operationId": op.ID}
	if op.Description != "" {
		o["description"] = op.Description
	}
	if i := strings.IndexByte(op.ID, '.'); i > 0 {
		o["tags"] = []any{op.ID[:i]}
	}
	var params []any
	for _, m := range pathParam.FindAllStringSubmatch(op.Path, -1) {
		params = append(params, map[string]any{
			"name": strings.TrimSuffix(m[1], "..."), "in": "path", "required": true,
			"schema": map[string]any{"type": "string"},
		})
	}
	// Request and query are refined together, as the validator does.
	var reqS, qS *gschema.Schema
	var err error
	if op.Request != nil {
		if reqS, err = b.inline(reflect.TypeOf(op.Request)); err != nil {
			return nil, fmt.Errorf("op %q request: %w", op.ID, err)
		}
	}
	if op.Query != nil {
		if qS, err = b.inline(reflect.TypeOf(op.Query)); err != nil {
			return nil, fmt.Errorf("op %q query: %w", op.ID, err)
		}
	}
	if op.Refine != nil {
		op.Refine(reqS, qS)
	}
	if qS != nil {
		qm, err := toMap(qS)
		if err != nil {
			return nil, err
		}
		props, _ := qm["properties"].(map[string]any)
		required := map[string]bool{}
		if r, ok := qm["required"].([]any); ok {
			for _, n := range r {
				required[n.(string)] = true
			}
		}
		names := make([]string, 0, len(props))
		for n := range props {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			p := map[string]any{"name": n, "in": "query", "required": required[n], "schema": props[n]}
			if d, ok := props[n].(map[string]any)["description"]; ok {
				p["description"] = d
			}
			params = append(params, p)
		}
	}
	if len(params) > 0 {
		o["parameters"] = params
	}
	if reqS != nil {
		rm, err := toMap(reqS)
		if err != nil {
			return nil, err
		}
		var schema any = rm
		if name, ok := b.names[deref(reflect.TypeOf(op.Request))]; ok {
			if err := b.put(name, rm); err != nil {
				return nil, fmt.Errorf("op %q: %w", op.ID, err)
			}
			schema = map[string]any{"$ref": refPrefix + name}
		}
		o["requestBody"] = map[string]any{"required": true,
			"content": map[string]any{"application/json": map[string]any{"schema": schema}}}
	}

	resp := map[string]any{}
	for status, v := range op.Response {
		r := map[string]any{"description": http.StatusText(status)}
		if v != nil {
			s, err := b.ref(reflect.TypeOf(v), nil)
			if err != nil {
				return nil, fmt.Errorf("op %q response %d: %w", op.ID, status, err)
			}
			r["content"] = map[string]any{"application/json": map[string]any{"schema": s}}
		}
		resp[strconv.Itoa(status)] = r
	}
	if op.Stream != nil {
		ct := op.Stream.ContentType
		if ct == "" {
			ct = "text/event-stream"
		}
		resp["200"] = map[string]any{
			"description": "Server-sent events. The SSE event name is the message type and the data line is its payload.",
			"content":     map[string]any{ct: map[string]any{"schema": map[string]any{"$ref": refPrefix + op.Stream.Event}}},
		}
	}
	if len(op.Errors) > 0 {
		eb, err := b.ref(reflect.TypeOf(httpapi.ErrorBody{}), nil)
		if err != nil {
			return nil, err
		}
		for _, s := range op.Errors {
			resp[strconv.Itoa(s)] = map[string]any{"description": http.StatusText(s),
				"content": map[string]any{"application/json": map[string]any{"schema": eb}}}
		}
	}
	o["responses"] = resp
	return o, nil
}

func deref(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// inline is the schema of t itself with nested components as markers still
// in place (resolved by toMap).
func (b *builder) inline(t reflect.Type) (*gschema.Schema, error) {
	ts := make(map[reflect.Type]*gschema.Schema, len(b.markers))
	for k, v := range b.markers {
		ts[k] = v
	}
	delete(ts, deref(t))
	s, err := gschema.ForType(t, &gschema.ForOptions{TypeSchemas: ts})
	if err != nil {
		return nil, err
	}
	if err := omitEmpty(t, s); err != nil {
		return nil, err
	}
	return s, nil
}

// ---- Event ----

func eventName(typ string) string {
	var sb strings.Builder
	sb.WriteString("Event")
	for _, p := range strings.FieldsFunc(typ, func(r rune) bool { return r == '.' || r == '_' || r == '-' }) {
		sb.WriteString(title(p))
	}
	return sb.String()
}

// event adds one schema per message type and the Event oneOf over them.
func (b *builder) event(types []string, payloads map[string]any) error {
	var oneOf []any
	mapping := map[string]any{}
	for _, typ := range types {
		data, err := b.ref(reflect.TypeOf(payloads[typ]), nil)
		if err != nil {
			return fmt.Errorf("event %q: %w", typ, err)
		}
		name := eventName(typ)
		v := map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":   map[string]any{"type": "integer", "minimum": 1, "description": "Event id; absent on server.connected, server.heartbeat and server.resync."},
				"type": map[string]any{"const": typ},
				"data": data,
			},
			"required":             []any{"type", "data"},
			"additionalProperties": false,
		}
		if err := b.put(name, v); err != nil {
			return err
		}
		oneOf = append(oneOf, map[string]any{"$ref": refPrefix + name})
		mapping[typ] = refPrefix + name
	}
	return b.put("Event", map[string]any{
		"description":   "One Event_Stream message. On the wire the SSE event name is type and the data line is data.",
		"oneOf":         oneOf,
		"discriminator": map[string]any{"propertyName": "type", "mapping": mapping},
	})
}

// ---- encoding/json omitempty ----
//
// A field tagged omitempty is left out of the encoded value when it is empty
// (empty string, zero number, false, nil pointer or interface, empty slice or
// map). A value the contract allowed but Go would drop is not a faithful
// description of the wire, so the schema excludes it: "" gets minLength 1, 0 is
// removed from the number range, false becomes const true, an empty slice or
// map gets minItems / minProperties 1, and null is removed where it would
// decode to a nil value. A non-nil pointer is never omitted, so a pointer
// keeps every value of its target.

// omitEmpty applies the omitempty rules to s, the schema ForType produced for
// t, in every struct reachable inline from t. Named components (markers) get
// their own pass when they are built.
func omitEmpty(t reflect.Type, s *gschema.Schema) error {
	return (&omitter{}).walk(t, s)
}

// omitter walks a Go type and its schema together. refs resolves a $ref to a
// component schema (nil for schemas that have no references); done stops a
// component from being visited twice.
type omitter struct {
	refs map[string]*gschema.Schema
	done map[string]bool
}

func (o *omitter) walk(t reflect.Type, s *gschema.Schema) error {
	if s == nil || strings.HasPrefix(s.Title, markerPrefix) {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if s.Ref != "" {
		target, ok := o.refs[s.Ref]
		if !ok || o.done[s.Ref] {
			return nil
		}
		o.done[s.Ref] = true
		return o.walk(t, target)
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 && t.Kind() == reflect.Slice {
			return nil // []byte is a base64 string
		}
		return o.walk(t.Elem(), s.Items)
	case reflect.Map:
		return o.walk(t.Elem(), s.AdditionalProperties)
	case reflect.Struct:
		return o.structFields(t, s)
	}
	return nil
}

func (o *omitter) structFields(t reflect.Type, s *gschema.Schema) error {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				if err := o.structFields(ft, s); err != nil {
					return err
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		ps := s.Properties[name]
		if ps == nil {
			continue
		}
		if err := o.walk(f.Type, ps); err != nil {
			return err
		}
		if !hasOption(opts, "omitempty") {
			continue
		}
		if err := dropEmpty(f.Type, ps); err != nil {
			return fmt.Errorf("field %s.%s: %w", t, f.Name, err)
		}
	}
	return nil
}

func hasOption(opts, want string) bool {
	for _, o := range strings.Split(opts, ",") {
		if o == want {
			return true
		}
	}
	return false
}

// dropEmpty removes the values Go would omit from the schema of one field.
func dropEmpty(ft reflect.Type, ps *gschema.Schema) error {
	switch ft.Kind() {
	case reflect.Pointer:
		dropNull(ps)
		return nil
	case reflect.Interface:
		return nil // an unconstrained value; nothing to exclude
	}
	if ft == rawMessage {
		return nil // an encoded value; "null" is not empty
	}
	if strings.HasPrefix(ps.Title, markerPrefix) {
		return nil // a named component decides its own values
	}
	switch ft.Kind() {
	case reflect.String:
		if ps.MinLength == nil || *ps.MinLength < 1 {
			one := 1
			ps.MinLength = &one
		}
		if len(ps.Enum) > 0 {
			var kept []any
			for _, e := range ps.Enum {
				if e != "" {
					kept = append(kept, e)
				}
			}
			ps.Enum = kept
		}
	case reflect.Bool:
		var tr any = true
		ps.Const = &tr
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return excludeZero(ps)
	case reflect.Float32, reflect.Float64:
		return fmt.Errorf("omitempty on a float cannot be expressed without exclusive bounds")
	case reflect.Slice:
		dropNull(ps)
		one := 1
		if ps.MinItems == nil || *ps.MinItems < 1 {
			ps.MinItems = &one
		}
	case reflect.Map:
		dropNull(ps)
		one := 1
		if ps.MinProperties == nil || *ps.MinProperties < 1 {
			ps.MinProperties = &one
		}
	}
	return nil
}

// dropNull removes "null" from the type of s.
func dropNull(s *gschema.Schema) {
	for _, list := range []*[]*gschema.Schema{&s.AnyOf, &s.OneOf} {
		var kept []*gschema.Schema
		for _, m := range *list {
			if m.Type != "null" {
				kept = append(kept, m)
			}
		}
		*list = kept
	}
	if len(s.Types) == 0 {
		return
	}
	var kept []string
	for _, t := range s.Types {
		if t != "null" {
			kept = append(kept, t)
		}
	}
	if len(kept) == 1 {
		s.Type, s.Types = kept[0], nil
	} else {
		s.Types = kept
	}
}

// excludeZero removes 0 from the range of an integer schema: a bound when the
// range lies on one side of zero, otherwise a union of the negative and the
// positive part.
func excludeZero(ps *gschema.Schema) error {
	lo, hi := ps.Minimum, ps.Maximum
	canNeg := lo == nil || *lo < 0
	canPos := hi == nil || *hi > 0
	one, minusOne := 1.0, -1.0
	switch {
	case canNeg && canPos:
		neg := &gschema.Schema{Type: "integer", Minimum: lo, Maximum: &minusOne}
		pos := &gschema.Schema{Type: "integer", Minimum: &one, Maximum: hi}
		ps.Minimum, ps.Maximum = nil, nil
		ps.AnyOf = []*gschema.Schema{neg, pos}
	case canPos:
		if lo == nil || *lo < 1 {
			ps.Minimum = &one
		}
	case canNeg:
		if hi == nil || *hi > -1 {
			ps.Maximum = &minusOne
		}
	default:
		return fmt.Errorf("the range contains only 0")
	}
	return nil
}
