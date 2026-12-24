package provider

import "testing"

func TestClassifyProviderBodies(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   ErrKind
	}{
		{"openai insufficient_quota 429", 429, `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","code":"insufficient_quota"}}`, KindQuota},
		{"openai rate limit 429", 429, `{"error":{"message":"Rate limit reached for gpt-4","type":"requests","code":"rate_limit_exceeded"}}`, KindRateLimit},
		{"openai stream code prefix", 429, `insufficient_quota: You exceeded your current quota`, KindQuota},
		{"anthropic rate limit", 429, `{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your rate limit"}}`, KindRateLimit},
		{"anthropic billing 403", 403, `{"type":"error","error":{"type":"billing_error","message":"Your account has a billing issue"}}`, KindQuota},
		{"anthropic permission 403", 403, `{"type":"error","error":{"type":"permission_error","message":"nope"}}`, KindAuth},
		{"google quota exceeded 429", 429, `{"error":{"code":429,"message":"Quota exceeded for quota metric 'Generate Content API requests'","status":"RESOURCE_EXHAUSTED"}}`, KindQuota},
		{"google 429 plain", 429, `{"error":{"code":429,"message":"Resource has been exhausted","status":"RESOURCE_EXHAUSTED"}}`, KindRateLimit},
		{"openrouter 402", 402, `{"error":{"message":"Insufficient credits. Add more using https://openrouter.ai/credits","code":402}}`, KindQuota},
		{"openrouter 429", 429, `{"error":{"message":"Provider returned error","code":429}}`, KindRateLimit},
		{"deepseek 402", 402, `{"error":{"message":"Insufficient Balance","type":"unknown_error","code":"invalid_request_error"}}`, KindQuota},
		{"deepseek 429", 429, `{"error":{"message":"Rate Limit Reached","type":"rate_limit_reached_error"}}`, KindRateLimit},
		{"cerebras token quota is a rate limit", 429, `{"message":"Too many tokens","code":"token_quota_exceeded"}`, KindRateLimit},
		{"plain 401", 401, `{"error":{"message":"bad key"}}`, KindAuth},
		{"plain 500", 500, `oops`, KindServer},
	}
	for _, c := range cases {
		if got := Classify(c.status, c.body); got != c.want {
			t.Errorf("%s: Classify = %s, want %s", c.name, got, c.want)
		}
		if again := Classify(c.status, c.body); again != c.want {
			t.Errorf("%s: not deterministic", c.name)
		}
	}
}

func TestFromBodyQuotaIsNotRetryable(t *testing.T) {
	e := FromBody("openai", "m", 429, "You exceeded your current quota", `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`)
	if e.Kind != KindQuota || e.Retryable || e.Message != "You exceeded your current quota" {
		t.Fatalf("got %+v", e)
	}
	if e := FromStatus("x", "m", 429, "slow down"); e.Kind != KindRateLimit || !e.Retryable {
		t.Fatalf("rate limit changed: %+v", e)
	}
	if e := StreamError("x", "m", 0, KindServer, "insufficient_quota: out"); e.Kind != KindQuota || e.Retryable {
		t.Fatalf("stream quota: %+v", e)
	}
}
