// Package streamprop holds the script model and checks shared by the
// per-adapter stream order property tests (Property 16). A Script is a
// provider-neutral description of one response; each adapter test encodes it in
// that adapter's wire format and checks the parts that come back.
package streamprop

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Kind is the type of a script item.
type Kind int

const (
	Text Kind = iota
	Reasoning
	Tool
	// Redacted is a redacted thinking block. Only GenThinking draws it.
	Redacted
)

// Item is one logical element of a response.
type Item struct {
	Kind   Kind
	Chunks []string // Text, Reasoning: the deltas, in order, all non-empty
	// Signature is the thinking signature of a Reasoning item, "" for none.
	// Only GenThinking draws it.
	Signature string
	Data      string   // Redacted: the opaque block data
	ID        string   // Tool
	Name      string   // Tool
	Args      []byte   // Tool: complete JSON object
	Frags     []string // Tool: Args split into fragments, in order
}

// Script is a full response: items in order, then the token counts that the
// final Finish must carry.
type Script struct {
	Items   []Item
	In, Out int
	// Thinking marks a script drawn by GenThinking: every Reasoning item is
	// a thinking block that ends with a ReasoningEnd carrying its Signature,
	// and Redacted items appear. Checks of other scripts ignore ReasoningEnd
	// parts, so adapters that mark block ends still pass them.
	Thinking bool
}

// HasTool reports whether the script calls a tool.
func (s Script) HasTool() bool {
	for _, it := range s.Items {
		if it.Kind == Tool {
			return true
		}
	}
	return false
}

// WantReason is the finish reason every adapter should report for s.
func (s Script) WantReason() provider.FinishReason {
	if s.HasTool() {
		return provider.FinishToolCalls
	}
	return provider.FinishStop
}

// Gen draws a Script. With toolsLast, every Text and Reasoning item comes
// before every Tool item, which is the order chat-completions streams use
// (tool calls are only complete at the finish chunk).
func Gen(toolsLast bool) *rapid.Generator[Script] {
	return gen(toolsLast, false)
}

// GenThinking draws a Script whose alphabet adds thinking signatures and
// Redacted items, for adapters that stream thinking blocks (Anthropic,
// Bedrock). The expected parts include ReasoningEnd and RedactedReasoning.
func GenThinking(toolsLast bool) *rapid.Generator[Script] {
	return gen(toolsLast, true)
}

func gen(toolsLast, thinking bool) *rapid.Generator[Script] {
	return rapid.Custom(func(t *rapid.T) Script {
		s := Script{Thinking: thinking}
		n := rapid.IntRange(0, 6).Draw(t, "items")
		seenTool := false
		for i := 0; i < n; i++ {
			kinds := []Kind{Text, Reasoning, Tool}
			if thinking {
				kinds = append(kinds, Redacted)
			}
			if toolsLast && seenTool {
				kinds = []Kind{Tool}
			}
			k := rapid.SampledFrom(kinds).Draw(t, "kind")
			switch k {
			case Tool:
				seenTool = true
				s.Items = append(s.Items, drawTool(t, i))
				continue
			case Redacted:
				data := rapid.StringMatching(`[A-Za-z0-9+/]{1,24}={0,2}`).Draw(t, "data")
				s.Items = append(s.Items, Item{Kind: Redacted, Data: data})
				continue
			}
			chunks := rapid.SliceOfN(rapid.StringN(1, 12, -1), 1, 4).Draw(t, "chunks")
			it := Item{Kind: k, Chunks: chunks}
			if thinking && k == Reasoning {
				it.Signature = rapid.StringMatching(`([A-Za-z0-9+/]{1,24}={0,2})?`).Draw(t, "signature")
			}
			s.Items = append(s.Items, it)
		}
		s.In = rapid.IntRange(0, 100000).Draw(t, "in")
		s.Out = rapid.IntRange(0, 100000).Draw(t, "out")
		return s
	})
}

func drawTool(t *rapid.T, i int) Item {
	args := rapid.MapOfN(
		rapid.StringMatching(`[a-z][a-z0-9_]{0,6}`),
		rapid.OneOf(
			rapid.StringN(0, 10, -1).AsAny(),
			rapid.IntRange(-1000, 1000).AsAny(),
			rapid.Bool().AsAny(),
		),
		0, 3,
	).Draw(t, "args")
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	// Cut on rune boundaries so every fragment stays valid UTF-8 on the wire.
	runes := []rune(string(raw))
	cuts := rapid.SliceOfN(rapid.IntRange(0, len(runes)), 0, 4).Draw(t, "cuts")
	frags := splitRunes(runes, cuts)
	return Item{
		Kind:  Tool,
		ID:    "call_" + strconv.Itoa(i),
		Name:  rapid.StringMatching(`[a-z][a-z_]{0,8}`).Draw(t, "name"),
		Args:  raw,
		Frags: frags,
	}
}

func splitRunes(runes []rune, cuts []int) []string {
	sorted := append([]int(nil), cuts...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	var out []string
	prev := 0
	for _, c := range sorted {
		if c > prev {
			out = append(out, string(runes[prev:c]))
			prev = c
		}
	}
	if prev < len(runes) {
		out = append(out, string(runes[prev:]))
	}
	return out
}

// Normalize drops Usage and tool input parts and joins adjacent deltas of the
// same kind, so output can be compared with the script regardless of how an
// adapter chunks its deltas. Tool input is checked by checkToolInput.
func Normalize(parts []provider.Part) []provider.Part {
	var out []provider.Part
	for _, p := range parts {
		switch v := p.(type) {
		case provider.Usage, provider.ToolInputStart, provider.ToolInputDelta:
			continue
		case provider.TextDelta:
			if n := len(out); n > 0 {
				if prev, ok := out[n-1].(provider.TextDelta); ok {
					out[n-1] = provider.TextDelta{Text: prev.Text + v.Text}
					continue
				}
			}
		case provider.ReasoningDelta:
			if n := len(out); n > 0 {
				if prev, ok := out[n-1].(provider.ReasoningDelta); ok {
					out[n-1] = provider.ReasoningDelta{Text: prev.Text + v.Text}
					continue
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// Expected is the normalized part sequence for s, ending in its Finish.
func (s Script) Expected() []provider.Part {
	var raw []provider.Part
	for _, it := range s.Items {
		switch it.Kind {
		case Text:
			for _, c := range it.Chunks {
				raw = append(raw, provider.TextDelta{Text: c})
			}
		case Reasoning:
			for _, c := range it.Chunks {
				raw = append(raw, provider.ReasoningDelta{Text: c})
			}
			if s.Thinking {
				raw = append(raw, provider.ReasoningEnd{Signature: it.Signature})
			}
		case Redacted:
			raw = append(raw, provider.RedactedReasoning{Data: it.Data})
		case Tool:
			raw = append(raw, provider.ToolCall{ID: it.ID, Name: it.Name, Arguments: it.Args})
		}
	}
	out := Normalize(raw)
	return append(out, provider.Finish{Reason: s.WantReason(), InputTokens: s.In, OutputTokens: s.Out})
}

// Check fails t unless the stream ended without error, yielded exactly the
// parts of s in order, and ended with exactly one Finish.
func Check(t *rapid.T, s Script, parts []provider.Part, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("stream error: %v", err)
	}
	finishes := 0
	for _, p := range parts {
		if _, ok := p.(provider.Finish); ok {
			finishes++
		}
	}
	if finishes != 1 {
		t.Fatalf("got %d Finish parts, want 1: %#v", finishes, parts)
	}
	if msg := checkToolInput(parts, nil); msg != "" {
		t.Fatalf("%s: %#v", msg, parts)
	}
	got, want := Normalize(s.visible(parts)), s.Expected()
	if len(got) != len(want) {
		t.Fatalf("got %d parts, want %d\ngot:  %#v\nwant: %#v", len(got), len(want), got, want)
	}
	for i := range want {
		if !samePart(got[i], want[i]) {
			t.Fatalf("part %d differs\ngot:  %#v\nwant: %#v", i, got[i], want[i])
		}
	}
}

// CheckStreamsToolInput fails t unless every tool call of s was announced by a
// ToolInputStart with its id and name, and its ToolInputDelta parts join to
// its arguments. Use it for adapters whose wire format streams arguments.
func CheckStreamsToolInput(t *rapid.T, s Script, parts []provider.Part) {
	t.Helper()
	var want []Item
	for _, it := range s.Items {
		if it.Kind == Tool {
			want = append(want, it)
		}
	}
	if msg := checkToolInput(parts, want); msg != "" {
		t.Fatalf("%s: %#v", msg, parts)
	}
}

// checkToolInput returns "" when the tool input parts are consistent: each
// ToolInputStart comes once, before its deltas and its ToolCall (same id and
// name), deltas belong to an open call, and the deltas of a call, when any,
// join to JSON equal to its arguments. Every call in required must have been
// started.
func checkToolInput(parts []provider.Part, required []Item) string {
	type input struct {
		name   string
		text   bytes.Buffer
		closed bool
	}
	open := map[string]*input{}
	for _, p := range parts {
		switch v := p.(type) {
		case provider.ToolInputStart:
			if open[v.ID] != nil {
				return "ToolInputStart repeated for " + v.ID
			}
			open[v.ID] = &input{name: v.Name}
		case provider.ToolInputDelta:
			in := open[v.ID]
			if in == nil || in.closed {
				return "ToolInputDelta outside its call " + v.ID
			}
			in.text.WriteString(v.Text)
		case provider.ToolCall:
			in := open[v.ID]
			if in == nil {
				continue // complete call only; consumers synthesize start and end
			}
			if in.closed || in.name != v.Name {
				return "ToolCall does not match its ToolInputStart " + v.ID
			}
			in.closed = true
			if in.text.Len() > 0 && !jsonEqual(in.text.Bytes(), v.Arguments) {
				return "ToolInputDelta parts do not join to the arguments of " + v.ID
			}
		}
	}
	for _, it := range required {
		in := open[it.ID]
		if in == nil || !in.closed || in.name != it.Name || !jsonEqual(in.text.Bytes(), it.Args) {
			return "tool input not streamed for " + it.ID
		}
	}
	return ""
}

// CheckTruncated fails t unless a stream cut before its finish event ends with
// a retryable dropped-stream error and no Finish part.
func CheckTruncated(t *rapid.T, parts []provider.Part, err error) {
	t.Helper()
	for _, p := range parts {
		if _, ok := p.(provider.Finish); ok {
			t.Fatalf("truncated stream yielded Finish: %#v", parts)
		}
	}
	var pe *provider.Error
	if !errors.As(err, &pe) || pe.Kind != provider.KindDropped || !provider.IsRetryable(err) {
		t.Fatalf("truncated stream error = %v, want retryable dropped", err)
	}
}

// visible drops ReasoningEnd parts unless s is a thinking script, so scripts
// drawn by Gen do not depend on whether an adapter marks block ends.
func (s Script) visible(parts []provider.Part) []provider.Part {
	if s.Thinking {
		return parts
	}
	var out []provider.Part
	for _, p := range parts {
		if _, ok := p.(provider.ReasoningEnd); !ok {
			out = append(out, p)
		}
	}
	return out
}

func samePart(a, b provider.Part) bool {
	ta, ok := a.(provider.ToolCall)
	if !ok {
		return reflect.DeepEqual(a, b)
	}
	tb, ok := b.(provider.ToolCall)
	if !ok || ta.ID != tb.ID || ta.Name != tb.Name {
		return false
	}
	return jsonEqual(ta.Arguments, tb.Arguments)
}

func jsonEqual(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// Collect drains a stream, returning the parts seen before any error.
func Collect(seq func(yield func(provider.Part, error) bool)) ([]provider.Part, error) {
	var parts []provider.Part
	var err error
	seq(func(p provider.Part, e error) bool {
		if e != nil {
			err = e
			return false
		}
		parts = append(parts, p)
		return true
	})
	return parts, err
}

// SameParts reports whether the normalized got equals want, comparing tool
// arguments as JSON.
func SameParts(got, want []provider.Part) bool {
	got = Normalize(got)
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if !samePart(got[i], want[i]) {
			return false
		}
	}
	return true
}
