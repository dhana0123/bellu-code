package openaicompat

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Reasoning replay, ported from openai-chat.ts (reasoningDelta, detailText,
// appendReasoningDetails, lowerAssistantMessage) and the OpenRouter
// reasoning_details handling.

const (
	fieldReasoningContent = "reasoning_content"
	fieldReasoning        = "reasoning"
	fieldReasoningText    = "reasoning_text"
	fieldReasoningDetails = "reasoning_details"
)

// reasoningFields is the reasoning part of one streamed delta.
type reasoningFields struct {
	ReasoningContent string   `json:"reasoning_content"`
	Reasoning        string   `json:"reasoning"`
	ReasoningText    string   `json:"reasoning_text"`
	Details          []detail `json:"reasoning_details"`
}

// reasoningDelta returns the field and text of the first non-empty reasoning
// scalar: reasoning_content, reasoning, reasoning_text. It returns empty
// values when none is set (an empty DeepSeek reasoning_content is no delta).
func reasoningDelta(d reasoningFields) (field, text string) {
	switch {
	case d.ReasoningContent != "":
		return fieldReasoningContent, d.ReasoningContent
	case d.Reasoning != "":
		return fieldReasoning, d.Reasoning
	case d.ReasoningText != "":
		return fieldReasoningText, d.ReasoningText
	}
	return "", ""
}

// detail is one reasoning_details entry. Every field is kept so OpenRouter
// entries replay unchanged.
type detail map[string]any

func (d detail) str(k string) string { s, _ := d[k].(string); return s }

func (d detail) kind() string { return d.str("type") }

// detailText joins the visible text of details. Kimi streams its full
// thinking through reasoning_content, so its summary entries only count when
// hideKimiSummary is false.
func detailText(details []detail, hideKimiSummary bool) string {
	var b strings.Builder
	for _, d := range details {
		switch d.kind() {
		case "reasoning.text":
			b.WriteString(d.str("text"))
		case "reasoning.summary":
			b.WriteString(d.str("summary"))
		case "summary":
			if !hideKimiSummary {
				b.WriteString(d.str("summary"))
			}
		}
	}
	return b.String()
}

// appendDetails appends src to dst, merging an entry into the previous one
// when both are consecutive text or summary deltas of the same kind. Encrypted
// entries never merge. dst is not modified in place beyond its tail.
func appendDetails(dst, src []detail) []detail {
	for _, d := range src {
		if n := len(dst); n > 0 {
			if m, ok := mergeDetails(dst[n-1], d); ok {
				dst[n-1] = m
				continue
			}
		}
		dst = append(dst, d)
	}
	return dst
}

func mergeDetails(prev, cur detail) (detail, bool) {
	if prev.kind() != cur.kind() || conflicting(prev, cur) {
		return nil, false
	}
	var key string
	switch prev.kind() {
	case "reasoning.text":
		key = "text"
	case "reasoning.summary", "summary":
		key = "summary"
	default:
		return nil, false
	}
	m := detail{}
	for k, v := range prev {
		m[k] = v
	}
	for k, v := range cur {
		m[k] = v
	}
	m[key] = prev.str(key) + cur.str(key)
	// The first non-empty signature and format win.
	for _, k := range []string{"signature", "format"} {
		if v := firstDetailValue(prev[k], cur[k]); v != nil {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
	return m, true
}

func firstDetailValue(a, b any) any {
	if s, ok := a.(string); ok && s != "" {
		return a
	}
	if s, ok := b.(string); ok && s != "" {
		return b
	}
	if a != nil {
		return a
	}
	return b
}

func conflicting(prev, cur detail) bool {
	for _, k := range []string{"id", "index", "format"} {
		a, b := prev[k], cur[k]
		if a != nil && b != nil && !reflect.DeepEqual(a, b) {
			return true
		}
	}
	a, b := prev.str("signature"), cur.str("signature")
	return a != "" && b != "" && a != b
}

// encodeDetails is the ReasoningEnd.Signature form of details: a JSON array.
// It returns "" for no details.
func encodeDetails(details []detail) string {
	if len(details) == 0 {
		return ""
	}
	b, err := json.Marshal(details)
	if err != nil {
		return ""
	}
	return string(b)
}

// decodeDetails parses a Signature written by encodeDetails. Any other
// signature (for example another provider's) yields nil.
func decodeDetails(sig string) []detail {
	if !strings.HasPrefix(sig, "[") {
		return nil
	}
	var out []detail
	if json.Unmarshal([]byte(sig), &out) != nil {
		return nil
	}
	for _, d := range out {
		if d == nil || d.kind() == "" {
			return nil
		}
	}
	return out
}

// lowerReasoning returns the extra wire fields for one assistant message
// built from its thinking blocks. field is the model's Interleaved_Field
// ("" when unset). It returns nil when effort is EffortNone (Req 7.5), when
// there are no thinking blocks, or when no field applies (Req 7.3).
func lowerReasoning(blocks []provider.Block, field string, openrouter bool, effort provider.Effort) map[string]any {
	if effort == provider.EffortNone {
		return nil
	}
	var text strings.Builder
	var details []detail
	seen := false
	for _, b := range blocks {
		if b.Kind != provider.BlockThinking {
			continue
		}
		seen = true
		text.WriteString(b.Text)
		details = append(details, decodeDetails(b.Signature)...)
	}
	if !seen {
		return nil
	}
	kimi := false
	for _, d := range details {
		if k := d.kind(); k == "summary" || k == "encrypted" {
			kimi = true
		}
	}
	configured := field
	if field == "" && kimi {
		// Kimi expects reasoning_content even when thinking arrived only
		// through details.
		field = fieldReasoningContent
	}
	out := map[string]any{}
	if len(details) > 0 && (configured == "" || configured == fieldReasoningDetails || openrouter) {
		if !openrouter {
			details = stripKimiIndex(details)
		}
		out[fieldReasoningDetails] = details
	}
	if field != "" && field != fieldReasoningDetails {
		out[field] = text.String()
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// stripKimiIndex drops the stream-only index Kimi rejects on requests.
func stripKimiIndex(details []detail) []detail {
	out := make([]detail, len(details))
	for i, d := range details {
		switch d.kind() {
		case "summary":
			out[i] = detail{"type": "summary", "summary": d["summary"]}
		case "encrypted":
			out[i] = detail{"type": "encrypted", "encrypted": d["encrypted"]}
		default:
			out[i] = d
		}
	}
	return out
}
