package bedrock

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// MaxOut is sent as inferenceConfig.maxTokens (Req 6.10).
func TestBuildSendsMaxOutAsMaxTokens(t *testing.T) {
	in, _, err := New(Config{}).build(provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 8192})
	if err != nil {
		t.Fatal(err)
	}
	if in.InferenceConfig == nil || in.InferenceConfig.MaxTokens == nil || *in.InferenceConfig.MaxTokens != 8192 {
		t.Fatalf("InferenceConfig = %+v", in.InferenceConfig)
	}
}
