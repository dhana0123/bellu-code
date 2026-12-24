package bedrock

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Converse has no "none" choice: the tools stay and no choice is sent.
func TestToolChoiceNoneKeepsToolsWithoutChoice(t *testing.T) {
	tools := []provider.ToolSpec{{Name: "read"}, {Name: "edit"}}
	none, err := New(Config{}).buildInput(provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", Tools: tools, ToolChoice: provider.ToolChoiceNone})
	if err != nil {
		t.Fatal(err)
	}
	auto, _ := New(Config{}).buildInput(provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", Tools: tools})
	// Two tool specs and the default cache point after the last one.
	if none.ToolConfig == nil || len(none.ToolConfig.Tools) != 3 || none.ToolConfig.ToolChoice != nil {
		t.Fatalf("tool config = %+v", none.ToolConfig)
	}
	if len(auto.ToolConfig.Tools) != len(none.ToolConfig.Tools) {
		t.Fatal("tool list differs between auto and none")
	}
}

func TestTooLongIsContextOverflow(t *testing.T) {
	req := provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}
	p := serve(t, nil, 400, `{"message":"Input is too long for requested model."}`, nil, nil)
	_, err := collect(t, p, req)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable {
		t.Fatalf("http: %#v", err)
	}
	p = serve(t, []ev{
		{kind: "validationException", payload: `{"message":"The number of input tokens exceeds maximum length"}`, err: true},
	}, 200, "", nil, nil)
	_, err = collect(t, p, req)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow {
		t.Fatalf("stream: %#v", err)
	}
}

func TestUnknownStopReason(t *testing.T) {
	if got := mapReason(types.StopReason("brand_new_reason"), false); got != provider.FinishUnknown {
		t.Errorf("unknown: %s", got)
	}
	if mapReason(types.StopReasonEndTurn, true) != provider.FinishToolCalls || mapReason("", false) != provider.FinishStop {
		t.Error("end_turn and a missing reason fall back to the calls seen")
	}
}

func TestCachePointsInInput(t *testing.T) {
	req := provider.Request{
		Model:  "anthropic.claude-x",
		System: []string{"agent", "guidance", "baseline"},
		Tools:  []provider.ToolSpec{{Name: "read"}, {Name: "edit"}},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, Text: "a"},
			{Role: provider.RoleUser, Text: "next"},
		},
		Cache: provider.CachePlan{Key: "ses_1"},
	}
	in, err := New(Config{}).buildInput(req)
	if err != nil {
		t.Fatal(err)
	}
	isPoint := func(v any) bool {
		switch p := v.(type) {
		case *types.SystemContentBlockMemberCachePoint:
			return p.Value.Type == types.CachePointTypeDefault
		case *types.ToolMemberCachePoint:
			return p.Value.Type == types.CachePointTypeDefault
		case *types.ContentBlockMemberCachePoint:
			return p.Value.Type == types.CachePointTypeDefault
		}
		return false
	}
	// agent, point, guidance, baseline, point
	sys := in.System
	if len(sys) != 5 || !isPoint(sys[1]) || isPoint(sys[2]) || !isPoint(sys[4]) {
		t.Fatalf("system = %#v", sys)
	}
	tools := in.ToolConfig.Tools
	if len(tools) != 3 || !isPoint(tools[2]) || isPoint(tools[1]) {
		t.Fatalf("tools = %#v", tools)
	}
	points := 0
	for i, m := range in.Messages {
		for _, c := range m.Content {
			if isPoint(c) {
				points++
				if i != len(in.Messages)-1 {
					t.Fatalf("point in message %d", i)
				}
			}
		}
	}
	if last := in.Messages[len(in.Messages)-1].Content; points != 1 || !isPoint(last[len(last)-1]) {
		t.Fatalf("message points = %d", points)
	}

	req.Cache.TTL = "1h"
	in, _ = New(Config{}).buildInput(req)
	if p := in.ToolConfig.Tools[2].(*types.ToolMemberCachePoint); p.Value.Ttl != types.CacheTTLOneHour {
		t.Fatalf("ttl = %q", p.Value.Ttl)
	}
	req.Cache.Off = true
	in, _ = New(Config{}).buildInput(req)
	if len(in.System) != 3 || len(in.ToolConfig.Tools) != 2 || len(in.Messages[2].Content) != 1 {
		t.Fatal("off still adds cache points")
	}
}
