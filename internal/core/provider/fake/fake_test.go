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
