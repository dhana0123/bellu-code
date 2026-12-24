package bedrock

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: adaptive-model-layer, Property 15: Reasoning-off retry stays possible
//
// **Validates: Requirements 11.1, 12.1, 12.2**
func TestPropertyReasoningSentMatchesKeysWritten(t *testing.T) {
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	srv := streamprop.RejectServer(t)
	p := New(Config{
		Region:       "us-west-2",
		BaseEndpoint: srv.URL,
		Credentials:  credentials.NewStaticCredentialsProvider("AKID", "SECRET", ""),
		IdleTimeout:  5 * time.Second,
	})
	rapid.Check(t, func(t *rapid.T) {
		req := streamprop.GenRequest(t, []string{"anthropic.claude-opus-4-6-v1", "amazon.nova-2-lite-v1:0"})
		req.Reasoning = streamprop.GenAnyEffort(t, "effort")
		_, wrote, err := p.build(req)
		if err != nil {
			t.Skip("request does not build")
		}
		streamprop.CheckReasoningSent(t, p.Stream(context.Background(), req), wrote)
	})
}
