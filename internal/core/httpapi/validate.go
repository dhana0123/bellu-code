package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	gschema "github.com/google/jsonschema-go/jsonschema"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// MaxBodyBytes caps a request body before validation.
const MaxBodyBytes = 4 << 20

// validator holds the compiled request and query schemas of one Op.
type validator struct {
	body      *jsonschema.Schema
	query     *jsonschema.Schema
	queryType *gschema.Schema // for coercing query strings
	maxBody   int64           // body limit of the op; 0 means MaxBodyBytes
}

func newValidator(op contract.Op) (*validator, error) {
	var reqS, qS *gschema.Schema
	var err error
	if op.Request != nil {
		if reqS, err = gschema.ForType(reflect.TypeOf(op.Request), nil); err != nil {
			return nil, fmt.Errorf("op %q request schema: %w", op.ID, err)
		}
	}
	if op.Query != nil {
		if qS, err = gschema.ForType(reflect.TypeOf(op.Query), nil); err != nil {
			return nil, fmt.Errorf("op %q query schema: %w", op.ID, err)
		}
	}
	if op.Refine != nil {
		op.Refine(reqS, qS)
	}
	v := &validator{queryType: qS, maxBody: op.MaxBody}
	if v.body, err = compile(op.ID+"/request", reqS); err != nil {
		return nil, err
	}
	if v.query, err = compile(op.ID+"/query", qS); err != nil {
		return nil, err
	}
	return v, nil
}

func compile(name string, s *gschema.Schema) (*jsonschema.Schema, error) {
	if s == nil {
		return nil, nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	c := jsonschema.NewCompiler()
	loc := "mem:///" + name + ".json"
	if err := c.AddResource(loc, doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	cs, err := c.Compile(loc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return cs, nil
}

type ctxKey int

const queryKey ctxKey = 1

// check validates the query and the body. It returns the request to hand to
// the handler (body restored, coerced query in context) or a *ValidationError
// listing every failing path of both.
func (v *validator) check(r *http.Request) (*http.Request, error) {
	var fields []FieldError
	if v.query != nil {
		q := coerceQuery(r.URL.Query(), v.queryType)
		if err := v.query.Validate(q); err != nil {
			fields = append(fields, prefixFields("query", failures(err))...)
		}
		r = r.WithContext(context.WithValue(r.Context(), queryKey, q))
	}
	if v.body != nil {
		limit := int64(MaxBodyBytes)
		if v.maxBody > 0 {
			limit = v.maxBody
		}
		raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, limit))
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) && v.maxBody > 0 {
			return r, &codedError{code: CodePayloadTooLarge, message: "request body is too large"}
		}
		if err != nil {
			fields = append(fields, FieldError{Path: "body", Reason: "unreadable"})
		} else if len(bytes.TrimSpace(raw)) == 0 {
			fields = append(fields, FieldError{Path: "body", Reason: "required"})
		} else if doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw)); err != nil {
			fields = append(fields, FieldError{Path: "body", Reason: "invalid_json"})
		} else if err := v.body.Validate(doc); err != nil {
			fields = append(fields, prefixFields("body", failures(err))...)
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
	}
	if len(fields) == 0 {
		return r, nil
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Path < fields[j].Path })
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = f.Path + ": " + f.Reason
	}
	return r, &ValidationError{Message: strings.Join(parts, "; "), Fields: fields}
}

func prefixFields(prefix string, fs []FieldError) []FieldError {
	for i := range fs {
		if fs[i].Path == "" {
			fs[i].Path = prefix
		} else {
			fs[i].Path = prefix + "." + fs[i].Path
		}
	}
	return fs
}

// failures flattens a validation error into one entry per failing path and
// reason. Missing and unknown properties are reported at the property path.
func failures(err error) []FieldError {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return []FieldError{{Reason: err.Error()}}
	}
	seen := map[FieldError]bool{}
	var out []FieldError
	add := func(f FieldError) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		base := e.InstanceLocation
		join := func(extra string) string {
			return strings.Join(append(append([]string{}, base...), extra), ".")
		}
		switch k := e.ErrorKind.(type) {
		case *kind.Required:
			for _, m := range k.Missing {
				add(FieldError{Path: join(m), Reason: "required"})
			}
		case *kind.AdditionalProperties:
			for _, p := range k.Properties {
				add(FieldError{Path: join(p), Reason: "unknown_field"})
			}
		default:
			add(FieldError{Path: strings.Join(base, "."), Reason: reasonOf(e.ErrorKind)})
		}
	}
	walk(ve)
	return out
}

func reasonOf(k jsonschema.ErrorKind) string {
	kp := k.KeywordPath()
	if len(kp) == 0 {
		return "invalid"
	}
	switch kw := kp[len(kp)-1]; kw {
	case "maxLength":
		return "too_long"
	case "minLength":
		return "too_short"
	case "maxItems":
		return "too_many_items"
	case "minItems":
		return "too_few_items"
	case "maximum", "exclusiveMaximum":
		return "too_large"
	case "minimum", "exclusiveMinimum":
		return "too_small"
	case "type":
		return "wrong_type"
	case "enum", "const":
		return "not_allowed"
	default:
		return kw
	}
}

// coerceQuery turns query strings into the JSON types the schema declares.
// Values that do not parse stay strings, so validation reports wrong_type.
func coerceQuery(vals url.Values, s *gschema.Schema) map[string]any {
	out := make(map[string]any, len(vals))
	for k, vs := range vals {
		var ps *gschema.Schema
		if s != nil {
			ps = s.Properties[k]
		}
		if ps != nil && ps.Type == "array" {
			items := make([]any, len(vs))
			for i, v := range vs {
				items[i] = coerceScalar(v, ps.Items)
			}
			out[k] = items
			continue
		}
		out[k] = coerceScalar(vs[0], ps)
	}
	return out
}

func coerceScalar(v string, s *gschema.Schema) any {
	if s == nil {
		return v
	}
	switch s.Type {
	case "integer", "number":
		if _, err := strconv.ParseFloat(v, 64); err == nil {
			return json.Number(v)
		}
	case "boolean":
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return v
}

// DecodeBody decodes the validated request body of r into T.
func DecodeBody[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		return v, &ValidationError{Message: "body: invalid_json", Fields: []FieldError{{Path: "body", Reason: "invalid_json"}}}
	}
	return v, nil
}

// DecodeQuery decodes the validated query of r into T.
func DecodeQuery[T any](r *http.Request) (T, error) {
	var v T
	q, _ := r.Context().Value(queryKey).(map[string]any)
	raw, err := json.Marshal(q)
	if err == nil {
		err = json.Unmarshal(raw, &v)
	}
	return v, err
}
