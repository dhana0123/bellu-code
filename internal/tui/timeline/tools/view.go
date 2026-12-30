package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Rec is a decoded JSON object.
type Rec = map[string]any

// ToolView is the decoded form of a tool part that renderers read.
type ToolView struct {
	PartID string
	CallID string
	Tool   string
	Status string
	// Input is the decoded input object, empty when the input is absent or not
	// an object.
	Input Rec
	// RawInput is the input as text, for the generic summary.
	RawInput string
	Output   string
	Error    string
	Metadata Rec
	// ChildSession is the id of the subagent child session, "" when none.
	ChildSession string
}

// RenderCtx carries what a renderer needs besides the view.
type RenderCtx struct {
	Width   int
	Profile theme.Profile
	// Elapsed drives the spinner frame.
	Elapsed time.Duration
	// Expanded is the expand state of this row.
	Expanded bool
	// ShellLimit is the shell output line limit; 0 means the default.
	ShellLimit int
	// DiffWrap wraps long diff lines instead of cutting them (the diff_wrap
	// preference, Requirement 21.123).
	DiffWrap bool
}

func (c RenderCtx) width() int {
	if c.Width < 1 {
		return 80
	}
	return c.Width
}

// Renderer renders one tool call as lines no wider than ctx.Width.
type Renderer func(v ToolView, ctx RenderCtx) []string

// ViewOf decodes a tool part. ok is false for other part types.
func ViewOf(p wire.Part) (ToolView, bool) {
	t, ok := p.Tool()
	if !ok {
		return ToolView{}, false
	}
	v := ToolView{PartID: p.ID, CallID: p.CallID, Tool: t.Tool, Status: t.Status}
	v.Input, v.RawInput = decodeInput(t.Input)
	v.Output = textOf(t.Output)
	v.Error = errorOf(t.Error)
	var extra struct {
		Metadata Rec `json:"metadata"`
	}
	if json.Unmarshal(p.Data, &extra) == nil {
		v.Metadata = extra.Metadata
	}
	if v.Metadata == nil {
		v.Metadata = Rec{}
	}
	if Canonical(v.Tool) == "subagent" {
		v.ChildSession = str(v.Metadata["session_id"])
	}
	return v, true
}

func decodeInput(raw json.RawMessage) (Rec, string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return Rec{}, ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var o Rec
		if json.Unmarshal([]byte(s), &o) == nil && o != nil {
			return o, s
		}
		return Rec{}, s
	}
	var o Rec
	if json.Unmarshal(raw, &o) == nil && o != nil {
		return o, string(raw)
	}
	return Rec{}, string(raw)
}

func textOf(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Output string `json:"output"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Output != "" {
		return o.Output
	}
	return string(raw)
}

func errorOf(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Message != "" {
		return o.Message
	}
	return string(raw)
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// InputSummary is the generic input summary: "[k=v, k2=v2]" over the string,
// number and boolean fields (in input order), whitespace collapsed, at most
// MaxSummary characters. Without such fields it falls back to the raw input.
func InputSummary(v ToolView) string {
	s := orderedSummary(v)
	if s == "" {
		s = strings.Join(strings.Fields(v.RawInput), " ")
	}
	return clip(s, MaxSummary)
}

// MaxSummary is the longest generic input summary, in characters.
const MaxSummary = 200

func primitiveSummary(in Rec) string {
	keys := make([]string, 0, len(in))
	for k, val := range in {
		switch val.(type) {
		case string, float64, bool:
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%v", k, in[k])
	}
	return strings.Join(strings.Fields("["+strings.Join(parts, ", ")+"]"), " ")
}

// clip shortens s to at most n runes, ending in an ellipsis when cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// orderedSummary is primitiveSummary with the fields in the order they appear
// in the raw input, as the web formatter lists them. When the raw input is not
// a JSON object it falls back to the decoded input with keys sorted.
func orderedSummary(v ToolView) string {
	dec := json.NewDecoder(strings.NewReader(v.RawInput))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return primitiveSummary(v.Input)
	}
	var parts []string
	seen := map[string]int{}
	for dec.More() {
		kt, err := dec.Token()
		key, ok := kt.(string)
		if err != nil || !ok {
			return primitiveSummary(v.Input)
		}
		var val any
		if err := dec.Decode(&val); err != nil {
			return primitiveSummary(v.Input)
		}
		switch val.(type) {
		case string, float64, bool:
			p := fmt.Sprintf("%s=%v", key, val)
			if i, dup := seen[key]; dup {
				parts[i] = p
			} else {
				seen[key] = len(parts)
				parts = append(parts, p)
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(strings.Fields("["+strings.Join(parts, ", ")+"]"), " ")
}
