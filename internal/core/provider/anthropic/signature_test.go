package anthropic

import (
	"bytes"
	"context"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// parseLines runs parse over SSE data lines and returns the parts before
// Finish. It fails the test on a stream error.
func parseLines(t *testing.T, lines ...string) []provider.Part {
	t.Helper()
	var sse strings.Builder
	for _, l := range lines {
		sse.WriteString("data: " + l + "\n\n")
	}
	sse.WriteString(`data: {"type":"message_stop"}` + "\n\n")
	var parts []provider.Part
	New(Config{ID: ID}).parse(context.Background(), provider.Request{Model: "m"}, strings.NewReader(sse.String()),
		func(p provider.Part, err error) bool {
			if err != nil {
				t.Fatalf("stream error: %v", err)
			}
			switch p.(type) {
			case provider.Usage, provider.Finish:
			default:
				parts = append(parts, p)
			}
			return true
		})
	return parts
}

// captureWarn routes slog to a buffer for the test's duration.
func captureWarn(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// Req 5.1, 5.2, 5.8: signature chunks join in order, ReasoningEnd closes each
// thinking block before the next block's parts, and back-to-back blocks stay
// separate.
func TestParseThinkingSignature(t *testing.T) {
	got := parseLines(t,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"a"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"Eq"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"QB"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"b"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"hi"}}`,
		`{"type":"content_block_stop","index":2}`,
	)
	want := []provider.Part{
		provider.ReasoningDelta{Text: "a"},
		provider.ReasoningEnd{Signature: "EqQB"},
		provider.ReasoningDelta{Text: "b"},
		provider.ReasoningEnd{Signature: ""},
		provider.TextDelta{Text: "hi"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %#v\nwant %#v", got, want)
	}
}

// Req 5.9: a thinking block with no content_block_stop gets no ReasoningEnd.
func TestParseThinkingWithoutStop(t *testing.T) {
	got := parseLines(t,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"a"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
	)
	if want := []provider.Part{provider.ReasoningDelta{Text: "a"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %#v, want %#v", got, want)
	}
}

// Req 5.4: a non-empty redacted_thinking block is emitted in block order and
// its deltas are ignored.
func TestParseRedactedThinking(t *testing.T) {
	got := parseLines(t,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"x"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"EmwKAhgB"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"leak"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"y"}}`,
		`{"type":"content_block_stop","index":2}`,
	)
	want := []provider.Part{
		provider.TextDelta{Text: "x"},
		provider.RedactedReasoning{Data: "EmwKAhgB"},
		provider.TextDelta{Text: "y"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %#v\nwant %#v", got, want)
	}
}

// Req 4.6: malformed and field-less reasoning events are skipped with a
// warning, and the stream continues as if they were absent.
func TestParseSkipsMalformedReasoning(t *testing.T) {
	buf := captureWarn(t)
	got := parseLines(t,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":1}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"a"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s"}}`,
		`{"type":"content_block_delta","index":5,"delta":{"type":"signature_delta","signature":"orphan"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"ok"}}`,
		`{"type":"content_block_stop","index":2}`,
	)
	want := []provider.Part{
		provider.ReasoningDelta{Text: "a"},
		provider.ReasoningEnd{Signature: "s"},
		provider.TextDelta{Text: "ok"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %#v\nwant %#v", got, want)
	}
	logs := buf.String()
	if n := strings.Count(logs, "anthropic: skipped reasoning event"); n != 5 {
		t.Errorf("warnings = %d, want 5:\n%s", n, logs)
	}
	for _, typ := range []string{"type=thinking_delta", "type=signature_delta", "type=redacted_thinking"} {
		if !strings.Contains(logs, typ) {
			t.Errorf("no warning with %s:\n%s", typ, logs)
		}
	}
}
