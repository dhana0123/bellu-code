package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"github.com/tailscale/hujson"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	bellucfg "github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/schema"
)

// Layer is one parsed configuration source. Keys the source does not set keep
// their zero value, so layers can be merged by precedence.
type Layer struct {
	Source string
	Config Config
}

var (
	compileOnce sync.Once
	compiled    *jsonschema.Schema
	compileErr  error
)

func configSchema() (*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.Config))
		if err != nil {
			compileErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if err = c.AddResource("config.schema.json", doc); err != nil {
			compileErr = err
			return
		}
		compiled, compileErr = c.Compile("config.schema.json")
	})
	return compiled, compileErr
}

// ReadFile reads and parses the config file at path. A missing file is
// skipped: ok is false and the error is nil (Requirement 6.8).
func ReadFile(path string) (layer Layer, ok bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Layer{}, false, nil
	}
	if err != nil {
		return Layer{}, false, &ParseError{Source: path, Reason: err.Error()}
	}
	layer, err = Parse(path, data)
	if err != nil {
		return Layer{}, false, err
	}
	return layer, true, nil
}

var hujsonPos = regexp.MustCompile(`^hujson: line (\d+), column (\d+): (.*)$`)

// Parse reads a JSONC document (comments and trailing commas allowed),
// validates it against the config schema and returns the layer. Errors are
// *ParseError values that point at the first fault.
func Parse(path string, data []byte) (Layer, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return Layer{Source: path}, nil
	}
	root, err := hujson.Parse(data)
	if err != nil {
		pe := &ParseError{Source: path, Line: 1, Col: 1, Reason: err.Error()}
		if m := hujsonPos.FindStringSubmatch(err.Error()); m != nil {
			pe.Line, _ = strconv.Atoi(m[1])
			pe.Col, _ = strconv.Atoi(m[2])
			pe.Reason = m[3]
		}
		return Layer{}, pe
	}
	if _, isObj := root.Value.(*hujson.Object); !isObj {
		line, col := lineCol(data, root.StartOffset)
		return Layer{}, &ParseError{Source: path, Line: line, Col: col, Reason: "root must be an object"}
	}

	std, err := hujson.Standardize(data)
	if err != nil {
		return Layer{}, &ParseError{Source: path, Line: 1, Col: 1, Reason: err.Error()}
	}
	sch, err := configSchema()
	if err != nil {
		return Layer{}, fmt.Errorf("config schema: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(std))
	if err != nil {
		return Layer{}, &ParseError{Source: path, Line: 1, Col: 1, Reason: err.Error()}
	}
	if err := sch.Validate(inst); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			return Layer{}, locate(path, data, &root, ve)
		}
		return Layer{}, &ParseError{Source: path, Line: 1, Col: 1, Reason: err.Error()}
	}

	var cfg Config
	if err := json.Unmarshal(std, &cfg); err != nil {
		return Layer{}, &ParseError{Source: path, Line: 1, Col: 1, Reason: err.Error()}
	}
	if cfg.Intel != nil && cfg.Intel.URL != "" {
		if err := ValidateIntelURL(cfg.Intel.URL); err != nil {
			return Layer{}, &ParseError{Source: path, Path: "intel.url", Reason: err.Error()}
		}
	}
	if cfg.Vuln != nil && cfg.Vuln.GraphURL != "" {
		if err := bellucfg.ValidateGraphURL("vuln.graph_url", cfg.Vuln.GraphURL); err != nil {
			return Layer{}, &ParseError{Source: path, Path: "vuln.graph_url", Reason: err.Error()}
		}
	}
	return Layer{Source: path, Config: cfg}, nil
}

// locate maps the first leaf validation failure to a position in the source.
func locate(path string, data []byte, root *hujson.Value, ve *jsonschema.ValidationError) *ParseError {
	for len(ve.Causes) > 0 {
		ve = ve.Causes[0]
	}
	toks := append([]string(nil), ve.InstanceLocation...)
	if ap, ok := ve.ErrorKind.(*kind.AdditionalProperties); ok && len(ap.Properties) > 0 {
		toks = append(toks, ap.Properties[0])
	}
	off := offsetOf(root, toks)
	line, col := lineCol(data, off)
	return &ParseError{
		Source: path,
		Line:   line,
		Col:    col,
		Path:   strings.Join(toks, "."),
		Reason: ve.ErrorKind.LocalizedString(message.NewPrinter(language.English)),
	}
}

// offsetOf walks the AST along tokens and returns the offset of the member
// name (for object members) or the element (for array items). When a token
// cannot be resolved (for example a missing required key) the offset of the
// deepest value reached is returned.
func offsetOf(root *hujson.Value, toks []string) int {
	cur := root
	off := root.StartOffset
	for _, t := range toks {
		switch v := cur.Value.(type) {
		case *hujson.Object:
			found := false
			for i := range v.Members {
				m := &v.Members[i]
				if name, ok := m.Name.Value.(hujson.Literal); ok && name.String() == t {
					off = m.Name.StartOffset
					cur = &m.Value
					found = true
					break
				}
			}
			if !found {
				return off
			}
		case *hujson.Array:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(v.Elements) {
				return off
			}
			cur = &v.Elements[i]
			off = cur.StartOffset
		default:
			return off
		}
	}
	return off
}
