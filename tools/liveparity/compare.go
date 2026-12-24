package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// Diff is one difference between the two sides.
type Diff struct {
	Field    string
	Oracle   string
	Bellu    string
	Severity string // SevMismatch or SevNote
}

// Severities (design: Data Models).
const (
	SevMismatch = "mismatch"
	SevNote     = "note"
)

// reasoningFields are the request fields that carry reasoning settings.
var reasoningFields = []string{"thinking", "output_config", "reasoning", "reasoning_effort", "generationConfig.thinkingConfig"}

// maxTokenFields are the request fields that carry the output limit.
var maxTokenFields = []string{"max_tokens", "max_completion_tokens", "max_output_tokens", "generationConfig.maxOutputTokens"}

// Compare extracts the parity fields from both sides' exchanges and returns
// only the fields that differ, in a fixed order. The same inputs always give
// the same diffs (Req 17.12). model selects the requests of the case.
func Compare(model string, oracle, bellu []Exchange) []Diff {
	o, b := summarize(model, oracle), summarize(model, bellu)
	var out []Diff
	add := func(field, ov, bv, sev string) {
		if ov != bv {
			out = append(out, Diff{Field: field, Oracle: ov, Bellu: bv, Severity: sev})
		}
	}
	// Request fields (Req 17.4): reasoning and limit differences are mismatches.
	for _, f := range reasoningFields {
		add(f, o.reasoning[f], b.reasoning[f], SevMismatch)
	}
	add("max-token field", o.maxName, b.maxName, SevMismatch)
	add("max-token value class", o.maxClass, b.maxClass, SevMismatch)
	add("tool schema envelope", o.toolEnvelope, b.toolEnvelope, SevNote)
	for _, name := range unionKeys(o.toolSchemas, b.toolSchemas) {
		ov, oks := o.toolSchemas[name]
		bv, bks := b.toolSchemas[name]
		if oks && bks {
			add("tool schema "+name, ov, bv, SevNote)
		}
	}
	add("tool names", o.toolNames, b.toolNames, SevNote)
	add("tool call id shape", o.idShapes, b.idShapes, SevNote)
	sev := SevNote
	if o.replay != "n/a" && b.replay != "n/a" {
		sev = SevMismatch
	}
	add("replayed reasoning", o.replay, b.replay, sev)
	// Behaviour (Req 17.5).
	// One-sided rejection, or a request on one side only, is a mismatch.
	sev = SevNote
	if (o.acceptKind() == "accepted") != (b.acceptKind() == "accepted") {
		sev = SevMismatch
	}
	add("acceptance", o.accept, b.accept, sev)
	add("reasoning-off fallback", o.fallback, b.fallback, SevNote)
	add("text between tool calls", o.textBetween, b.textBetween, SevNote)
	add("tool calls", o.toolCalls, b.toolCalls, SevNote)
	add("finish reasons", o.finish, b.finish, SevNote)
	return out
}

// HasMismatch reports whether any diff is a mismatch.
func HasMismatch(d []Diff) bool {
	for _, x := range d {
		if x.Severity == SevMismatch {
			return true
		}
	}
	return false
}

type side struct {
	reasoning    map[string]string
	maxName      string
	maxClass     string
	toolEnvelope string
	toolSchemas  map[string]string
	toolNames    string
	idShapes     string
	replay       string
	accept       string
	fallback     string
	textBetween  string
	toolCalls    string
	finish       string
}

func (s side) acceptKind() string {
	switch {
	case strings.HasPrefix(s.accept, "accepted"):
		return "accepted"
	case strings.HasPrefix(s.accept, "rejected"):
		return "rejected"
	}
	return "none"
}

type genReq struct {
	ex   Exchange
	body map[string]any
}

func summarize(model string, exs []Exchange) side {
	s := side{reasoning: map[string]string{}, toolSchemas: map[string]string{}}
	var all []genReq
	for _, ex := range exs {
		if !isGeneration(ex) {
			continue
		}
		var body map[string]any
		_ = json.Unmarshal(ex.Body, &body)
		if body == nil {
			body = map[string]any{}
		}
		if !forModel(model, ex, body) {
			continue
		}
		all = append(all, genReq{ex, body})
	}
	var main []genReq // requests with tools are the agent turns; the rest are helpers such as title
	for _, g := range all {
		if len(toolList(g.body)) > 0 {
			main = append(main, g)
		}
	}
	if len(main) == 0 {
		main = all
	}
	if len(main) == 0 {
		s.accept, s.fallback = "no request", "no"
		s.replay, s.textBetween = "n/a", "n/a"
		s.toolEnvelope, s.toolNames, s.idShapes = "none", "none", "none"
		s.toolCalls, s.finish = "none", "none"
		s.maxName, s.maxClass = "none", "none"
		for _, f := range reasoningFields {
			s.reasoning[f] = "absent"
		}
		return s
	}
	first := main[0]
	if first.ex.Status >= 400 || first.ex.Status == 0 {
		s.accept = fmt.Sprintf("rejected (%d)", first.ex.Status)
	} else {
		s.accept = fmt.Sprintf("accepted (%d)", first.ex.Status)
	}
	for _, f := range reasoningFields {
		s.reasoning[f] = canon(lookup(first.body, f))
	}
	s.maxName, s.maxClass = "none", "none"
	for _, f := range maxTokenFields {
		if v := lookup(first.body, f); v != nil {
			s.maxName, s.maxClass = f, limitClass(v)
			break
		}
	}
	s.toolEnvelope, s.toolSchemas, s.toolNames = toolShapes(toolList(first.body))
	s.idShapes = idShapes(main)
	s.replay = replayed(main)
	s.fallback = "no"
	for i, g := range all {
		if g.ex.Status < 400 || !hasReasoning(g.body) {
			continue
		}
		for _, later := range all[i+1:] {
			if !hasReasoning(later.body) {
				s.fallback = "yes"
			}
		}
	}
	var seq []string
	var fins []string
	for _, g := range all {
		if g.ex.Status >= 400 {
			continue
		}
		t, f := parseStream(g.ex.Response)
		seq = append(seq, t...)
		fins = append(fins, f...)
	}
	var calls []string
	between := false
	lastCall, textAfter := -1, false
	for i, t := range seq {
		if strings.HasPrefix(t, "C:") {
			calls = append(calls, t[2:])
			if lastCall >= 0 && textAfter {
				between = true
			}
			lastCall, textAfter = i, false
		} else if lastCall >= 0 {
			textAfter = true
		}
	}
	s.toolCalls = strings.Join(calls, ",")
	if s.toolCalls == "" {
		s.toolCalls = "none"
	}
	s.textBetween = "no"
	if between {
		s.textBetween = "yes"
	}
	s.finish = strings.Join(fins, ",")
	if s.finish == "" {
		s.finish = "none"
	}
	return s
}

func isGeneration(ex Exchange) bool {
	if ex.Method != "POST" {
		return false
	}
	p, _, _ := strings.Cut(ex.Path, "?")
	return strings.HasSuffix(p, "/messages") || strings.HasSuffix(p, "/responses") ||
		strings.HasSuffix(p, "/chat/completions") || strings.Contains(p, ":streamGenerateContent") ||
		strings.Contains(p, ":generateContent")
}

func forModel(model string, ex Exchange, body map[string]any) bool {
	if m, ok := body["model"].(string); ok {
		return m == model
	}
	p, _, _ := strings.Cut(ex.Path, "?")
	return strings.Contains(p, "/models/") && (strings.Contains(p, "/"+model+":") || strings.Contains(p, "/"+url.PathEscape(model)+":")) || !strings.Contains(p, "/models/")
}

// lookup follows a dotted path in a JSON object.
func lookup(m map[string]any, path string) any {
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

func canon(v any) string {
	if v == nil {
		return "absent"
	}
	b, _ := json.Marshal(v) // map keys are sorted
	return string(b)
}

func limitClass(v any) string {
	n, ok := v.(float64)
	switch {
	case !ok:
		return "non-number"
	case n <= 1024:
		return "tiny (<=1024)"
	case n <= 8192:
		return "small (<=8192)"
	case n <= 32768:
		return "medium (<=32768)"
	}
	return "large (>32768)"
}

func hasReasoning(body map[string]any) bool {
	for _, f := range reasoningFields {
		if lookup(body, f) != nil {
			return true
		}
	}
	return false
}

// toolList returns the tool definitions of a request in any provider format,
// flattened to {name, envelope keys, schema}.
type toolDef struct {
	name   string
	keys   []string
	schema map[string]any
}

func toolList(body map[string]any) []toolDef {
	var out []toolDef
	raw, _ := body["tools"].([]any)
	add := func(m map[string]any) {
		name, _ := m["name"].(string)
		var keys []string
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		schema, _ := m["input_schema"].(map[string]any)
		if schema == nil {
			schema, _ = m["parameters"].(map[string]any)
		}
		out = append(out, toolDef{name, keys, schema})
	}
	for _, t := range raw {
		m, ok := t.(map[string]any)
		if !ok {
			continue
		}
		if fn, ok := m["function"].(map[string]any); ok { // chat completions
			add(fn)
		} else if decls, ok := m["functionDeclarations"].([]any); ok { // google
			for _, d := range decls {
				if dm, ok := d.(map[string]any); ok {
					add(dm)
				}
			}
		} else {
			add(m)
		}
	}
	return out
}

func toolShapes(tools []toolDef) (envelope string, schemas map[string]string, names string) {
	schemas = map[string]string{}
	envSet := map[string]bool{}
	var ns []string
	for _, t := range tools {
		ns = append(ns, t.name)
		for _, k := range t.keys {
			envSet[k] = true
		}
		var parts []string
		for k := range t.schema {
			parts = append(parts, k)
		}
		sort.Strings(parts)
		props, _ := t.schema["properties"].(map[string]any)
		var ps []string
		for name, p := range props {
			typ := "?"
			if pm, ok := p.(map[string]any); ok {
				if s, ok := pm["type"].(string); ok {
					typ = s
				} else if pm["type"] != nil {
					typ = canon(pm["type"])
				}
			}
			ps = append(ps, name+":"+typ)
		}
		sort.Strings(ps)
		schemas[t.name] = "keys=" + strings.Join(parts, ",") + " props=" + strings.Join(ps, ",")
	}
	sort.Strings(ns)
	envelope = strings.Join(sortedKeys(envSet), ",")
	names = strings.Join(ns, ",")
	if envelope == "" {
		envelope = "none"
	}
	if names == "" {
		names = "none"
	}
	return
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func unionKeys(a, b map[string]string) []string {
	set := map[string]bool{}
	for k := range a {
		set[k] = true
	}
	for k := range b {
		set[k] = true
	}
	return sortedKeys(set)
}

// idShapes lists the shape classes of tool call ids the side sent back in its
// requests: id prefix, length and charset.
func idShapes(reqs []genReq) string {
	set := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			typ, _ := x["type"].(string)
			for k, val := range x {
				if s, ok := val.(string); ok && s != "" {
					if (k == "id" && (typ == "tool_use" || typ == "function")) || (k == "call_id") || (k == "tool_call_id") || (k == "tool_use_id") {
						set[idClass(s)] = true
					}
				}
				walk(val)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, r := range reqs {
		for _, k := range []string{"messages", "input", "contents"} {
			walk(r.body[k])
		}
	}
	if len(set) == 0 {
		return "none"
	}
	return strings.Join(sortedKeys(set), "; ")
}

func idClass(id string) string {
	prefix := ""
	if i := strings.IndexAny(id, "_-"); i > 0 && i < 8 {
		prefix = id[:i+1]
	}
	rest := id[len(prefix):]
	hex, alnum, other := true, true, false
	for _, r := range rest {
		isDigit := r >= '0' && r <= '9'
		isHex := isDigit || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		isAlpha := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !isHex {
			hex = false
		}
		if !isDigit && !isAlpha {
			alnum = false
			if r != '_' && r != '-' {
				other = true
			}
		}
	}
	cs := "alnum+sym"
	switch {
	case other:
		cs = "other"
	case hex:
		cs = "hex"
	case alnum:
		cs = "alnum"
	}
	return fmt.Sprintf("%slen%d/%s", prefix, len(rest), cs)
}

// replayed reports whether a request after the first carries reasoning from an
// earlier assistant turn.
func replayed(reqs []genReq) string {
	if len(reqs) < 2 {
		return "n/a"
	}
	var found bool
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if t, _ := x["type"].(string); t == "thinking" || t == "redacted_thinking" || t == "reasoning" {
				found = true
			}
			if th, _ := x["thought"].(bool); th {
				found = true
			}
			for _, k := range []string{"thoughtSignature", "reasoning_content", "reasoning", "reasoning_details", "reasoning_text"} {
				if v, ok := x[k]; ok && v != nil && v != "" {
					found = true
				}
			}
			for _, val := range x {
				walk(val)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, r := range reqs[1:] {
		for _, k := range []string{"messages", "input", "contents"} {
			walk(r.body[k])
		}
	}
	if found {
		return "yes"
	}
	return "no"
}

// parseStream reads an SSE (or JSON) response and returns its ordered events
// ("T" for text, "C:<name>" for a tool call) and its finish reasons.
func parseStream(resp []byte) (events, finish []string) {
	var datas [][]byte
	for _, line := range bytes.Split(resp, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if rest, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			datas = append(datas, bytes.TrimSpace(rest))
		}
	}
	if len(datas) == 0 {
		datas = [][]byte{bytes.TrimSpace(resp)}
	}
	text := func() {
		if n := len(events); n == 0 || events[n-1] != "T" {
			events = append(events, "T")
		}
	}
	for _, d := range datas {
		var e map[string]any
		if json.Unmarshal(d, &e) != nil || e == nil {
			continue
		}
		typ, _ := e["type"].(string)
		switch {
		case typ == "content_block_start":
			if cb, _ := e["content_block"].(map[string]any); cb != nil && cb["type"] == "tool_use" {
				events = append(events, "C:"+str(cb["name"]))
			}
		case typ == "content_block_delta":
			if dl, _ := e["delta"].(map[string]any); dl != nil && dl["type"] == "text_delta" && str(dl["text"]) != "" {
				text()
			}
		case typ == "message_delta":
			if dl, _ := e["delta"].(map[string]any); dl != nil && str(dl["stop_reason"]) != "" {
				finish = append(finish, normFinish(str(dl["stop_reason"])))
			}
		case typ == "response.output_text.delta":
			text()
		case typ == "response.output_item.added":
			if it, _ := e["item"].(map[string]any); it != nil && it["type"] == "function_call" {
				events = append(events, "C:"+str(it["name"]))
			}
		case typ == "response.completed" || typ == "response.incomplete" || typ == "response.failed":
			r, _ := e["response"].(map[string]any)
			f := str(r["status"])
			if id, _ := r["incomplete_details"].(map[string]any); id != nil && str(id["reason"]) != "" {
				f = str(id["reason"])
			}
			if f == "" {
				f = strings.TrimPrefix(typ, "response.")
			}
			finish = append(finish, normFinish(f))
		}
		if chs, _ := e["choices"].([]any); len(chs) > 0 { // chat completions
			ch, _ := chs[0].(map[string]any)
			dl, _ := ch["delta"].(map[string]any)
			if str(dl["content"]) != "" {
				text()
			}
			if tcs, _ := dl["tool_calls"].([]any); tcs != nil {
				for _, tc := range tcs {
					if fn, _ := tc.(map[string]any)["function"].(map[string]any); fn != nil && str(fn["name"]) != "" {
						events = append(events, "C:"+str(fn["name"]))
					}
				}
			}
			if fr := str(ch["finish_reason"]); fr != "" {
				finish = append(finish, normFinish(fr))
			}
		}
		if cands, _ := e["candidates"].([]any); len(cands) > 0 { // google
			c, _ := cands[0].(map[string]any)
			content, _ := c["content"].(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if fc, _ := pm["functionCall"].(map[string]any); fc != nil {
					events = append(events, "C:"+str(fc["name"]))
				} else if th, _ := pm["thought"].(bool); !th && str(pm["text"]) != "" {
					text()
				}
			}
			if fr := str(c["finishReason"]); fr != "" {
				finish = append(finish, normFinish(fr))
			}
		}
	}
	return
}

func str(v any) string { s, _ := v.(string); return s }

func normFinish(s string) string {
	switch strings.ToLower(s) {
	case "end_turn", "stop", "completed":
		return "stop"
	case "tool_use", "tool_calls":
		return "tool_calls"
	case "max_tokens", "length", "max_output_tokens":
		return "length"
	}
	return strings.ToLower(s)
}
