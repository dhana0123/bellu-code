package fake_test

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

func run(p provider.Provider) ([]provider.Part, error) {
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
		if err != nil {
			return parts, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func TestParseReplaysTurnsInOrder(t *testing.T) {
	p, err := fake.Parse([]byte(`{"turns":[
	 {"parts":[{"type":"text","text":"a"},{"type":"tool_call","id":"c","name":"n"},{"type":"finish","reason":"tool_calls","input_tokens":1,"output_tokens":2}]},
	 {"error":{"kind":"rate_limit","status":429,"message":"slow"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	parts, err := run(p)
	if err != nil || len(parts) != 3 {
		t.Fatalf("%v %v", parts, err)
	}
	if f := parts[2].(provider.Finish); f.Reason != provider.FinishToolCalls || f.OutputTokens != 2 {
		t.Fatalf("%v", f)
	}
	if tc := parts[1].(provider.ToolCall); string(tc.Arguments) != "{}" {
		t.Fatalf("%s", tc.Arguments)
	}
	_, err = run(p)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindRateLimit || !pe.Retryable || pe.Provider != "fake" || pe.Model != "m" {
		t.Fatalf("%#v", err)
	}
	if len(p.Requests()) != 2 {
		t.Fatal("requests not recorded")
	}
}

func TestAppendsFinishAndRejectsBadFixture(t *testing.T) {
	parts, _ := run(fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "x"}}}))
	if len(parts) != 2 || parts[1].(provider.Finish).Reason != provider.FinishStop {
		t.Fatalf("%v", parts)
	}
	if _, err := fake.Parse([]byte(`{"turns":[{"parts":[{"type":"bogus"}]}]}`)); err == nil {
		t.Fatal("expected error")
	}
}

func TestScriptsOverflowLengthUnknownAndRecordsToolChoice(t *testing.T) {
	p := fake.New(fake.Overflow(), fake.Ended(provider.FinishLength, "part"), fake.Ended(provider.FinishUnknown, ""))
	req := provider.Request{Model: "m", Tools: []provider.ToolSpec{{Name: "read"}}, ToolChoice: provider.ToolChoiceNone}
	stream := func() ([]provider.Part, error) {
		var parts []provider.Part
		for part, err := range p.Stream(context.Background(), req) {
			if err != nil {
				return parts, err
			}
			parts = append(parts, part)
		}
		return parts, nil
	}
	_, err := stream()
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable || pe.Model != "m" {
		t.Fatalf("overflow: %#v", err)
	}
	parts, err := stream()
	if err != nil || len(parts) != 2 || parts[1].(provider.Finish).Reason != provider.FinishLength {
		t.Fatalf("length: %v %v", parts, err)
	}
	parts, err = stream()
	if err != nil || len(parts) != 1 || parts[0].(provider.Finish).Reason != provider.FinishUnknown {
		t.Fatalf("unknown: %v %v", parts, err)
	}
	for _, r := range p.Requests() {
		if r.ToolChoice != provider.ToolChoiceNone || len(r.Tools) != 1 {
			t.Fatalf("request not recorded as sent: %+v", r)
		}
	}

	fx, err := fake.Parse([]byte(`{"turns":[{"error":{"kind":"context_overflow","status":400,"message":"too long"}},
	 {"parts":[{"type":"finish","reason":"unknown"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(fx); err.(*provider.Error).Kind != provider.KindContextOverflow {
		t.Fatalf("fixture overflow: %v", err)
	}
	if parts, _ := run(fx); parts[0].(provider.Finish).Reason != provider.FinishUnknown {
		t.Fatalf("fixture unknown: %v", parts)
	}
}

// Requirement 22.2: fixtures can script streamed tool input.
func TestParsesToolInputParts(t *testing.T) {
	p, err := fake.Parse([]byte(`{"turns":[{"parts":[
	 {"type":"tool_input_start","id":"c","name":"read"},
	 {"type":"tool_input_delta","id":"c","text":"{}"},
	 {"type":"tool_call","id":"c","name":"read"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	parts, err := run(p)
	if err != nil || len(parts) != 4 {
		t.Fatalf("%v %v", parts, err)
	}
	if s := parts[0].(provider.ToolInputStart); s.ID != "c" || s.Name != "read" {
		t.Fatalf("%#v", s)
	}
	if d := parts[1].(provider.ToolInputDelta); d.ID != "c" || d.Text != "{}" {
		t.Fatalf("%#v", d)
	}
}

func TestScriptedErrorsCarryReasoningSent(t *testing.T) {
	p, err := fake.Parse([]byte(`{"turns":[{"error":{"kind":"invalid_request","status":400,"message":"no","reasoning_sent":true}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	_, serr := run(p)
	pe, ok := serr.(*provider.Error)
	if !ok || pe.Kind != provider.KindInvalidRequest || !pe.ReasoningSent {
		t.Fatalf("%#v", serr)
	}
	_, serr = run(fake.New(fake.Failed(provider.KindServer, "x", false, provider.TextDelta{Text: "a"})))
	if pe, ok := serr.(*provider.Error); !ok || pe.Kind != provider.KindServer || pe.ReasoningSent {
		t.Fatalf("%#v", serr)
	}
	_, serr = run(fake.New(fake.RejectsReasoning("bad")))
	if pe, ok := serr.(*provider.Error); !ok || !pe.ReasoningSent || pe.Message != "bad" {
		t.Fatalf("%#v", serr)
	}
}
