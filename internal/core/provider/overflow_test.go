package provider

import "testing"

func TestTooLongReadsProviderWording(t *testing.T) {
	cases := []struct {
		status int
		msg    string
		want   bool
	}{
		{400, "invalid_request_error: prompt is too long: 210000 tokens > 200000 maximum", true},
		{413, "request_too_large: Request exceeds the maximum size", true},
		{400, "This model's maximum context length is 128000 tokens. However, your messages resulted in 130000 tokens.", true},
		{400, "context_length_exceeded: Your input exceeds the context window of this model.", true},
		{400, "The input token count (1200000) exceeds the maximum number of tokens allowed (1048576).", true},
		{400, "ValidationException: Input is too long for requested model.", true},
		{0, "The number of input tokens exceeds maximum length", true},
		{400, "request (9000 tokens) exceeds the available context size (8192 tokens)", true},
		{400, "`inputs` tokens + `max_new_tokens` must be <= 4096", true},
		{429, "prompt is too long", false},                                // throttles are retried, not compacted
		{400, "Too many tokens, please wait before trying again.", false}, // throttle wording
		{400, "max_tokens must be less than or equal to 8192", false},     // output limit, not input
		{500, "prompt is too long", false},                                // server errors are not overflow
		{400, "temperature must be <= 2", false},
		{400, "messages: field required", false},
		{400, "", false},
	}
	for _, c := range cases {
		if got := TooLong(c.status, c.msg); got != c.want {
			t.Errorf("TooLong(%d, %q) = %v, want %v", c.status, c.msg, got, c.want)
		}
	}
}

func TestOverflowKindIsNotRetried(t *testing.T) {
	e := FromStatus("p", "m", 400, "prompt is too long")
	if e.Kind != KindContextOverflow || e.Retryable || e.Status != 400 {
		t.Fatalf("FromStatus: %+v", e)
	}
	if e := FromStatus("p", "m", 404, "prompt is too long"); e.Kind != KindUnknownModel {
		t.Fatalf("404 must stay unknown_model: %+v", e)
	}
	if e := StreamError("p", "m", 0, KindServer, "context_length_exceeded: too big"); e.Kind != KindContextOverflow || e.Retryable {
		t.Fatalf("StreamError server: %+v", e)
	}
	if e := StreamError("p", "m", 0, KindAuth, "prompt is too long"); e.Kind != KindAuth {
		t.Fatalf("StreamError keeps other kinds: %+v", e)
	}
	if e := StreamError("p", "m", 0, KindServer, "overloaded"); e.Kind != KindServer || !e.Retryable {
		t.Fatalf("StreamError plain server: %+v", e)
	}
	if KindOutputLimit.Retryable() || KindContextOverflow.Retryable() {
		t.Fatal("overflow and output limit must not be retryable")
	}
}
