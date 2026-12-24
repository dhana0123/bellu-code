package provider

import (
	"net/http"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var bodyFragments = []string{
	`{"error":{"code":"insufficient_quota"}}`, `{"type":"billing_error"}`, `{"__type":"ThrottlingException"}`,
	`quota exceeded`, `token_quota_exceeded`, `rate limit reached`, `too many requests`, `usage limit`,
	`limit exhausted`, `rate limit exhausted`, `insufficient balance`, `budget exceeded`,
	`{"code":"rate_limit_exceeded"}`, `usage_not_included: x`, `plain failure`, `Gateway: [CreditLimitExceeded] x`, "\n", "",
}

func genBody() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		parts := rapid.SliceOfN(rapid.OneOf(rapid.SampledFrom(bodyFragments), rapid.StringN(0, 20, 40)), 0, 4).Draw(t, "parts")
		return strings.Join(parts, " ")
	})
}

func genStatus() *rapid.Generator[int] {
	return rapid.OneOf(rapid.SampledFrom([]int{0, 400, 401, 402, 403, 404, 408, 413, 429, 500, 502, 503, 529}), rapid.IntRange(0, 599))
}

// Feature: opencode-parity-gaps, Property 12: Error classification is deterministic and quota is final
//
// **Validates: Requirements 11.1, 11.2, 11.4, 11.5**
func TestPropertyErrorClassificationDeterministicQuotaFinal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		status, body := genStatus().Draw(t, "status"), genBody().Draw(t, "body")
		k := Classify(status, body)
		if k2 := Classify(status, body); k != k2 {
			t.Fatalf("not deterministic: %q vs %q", k, k2)
		}
		if status == http.StatusPaymentRequired && k != KindQuota {
			t.Fatalf("402 classified %q", k)
		}
		e := FromBody("p", "m", status, body, "")
		if e.Kind == KindQuota && e.Retryable {
			t.Fatalf("quota error retryable: status %d body %q", status, body)
		}
		if k == KindQuota && e.Kind != KindQuota {
			t.Fatalf("Classify quota but FromBody %q", e.Kind)
		}
		s := StreamError("p", "m", status, KindServer, body)
		if s.Kind == KindQuota && s.Retryable {
			t.Fatalf("quota stream error retryable")
		}
	})
}

// Feature: opencode-parity-gaps, Property 13: Config headers win
//
// **Validates: Requirements 12.1, 12.2, 12.3**
func TestPropertyConfigHeadersWin(t *testing.T) {
	names := []string{"user-agent", "http-referer", "x-title", "x-custom", "authorization"}
	randCase := func(t *rapid.T, s string) string {
		var b strings.Builder
		for i, r := range s {
			if rapid.Bool().Draw(t, "upper"+string(rune('a'+i%26))) {
				b.WriteString(strings.ToUpper(string(r)))
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.SampledFrom([]string{"openrouter", "azure", "github-copilot", "openai", "xai", "x"}).Draw(t, "provider")
		picked := rapid.SliceOfDistinct(rapid.SampledFrom(names), func(s string) string { return s }).Draw(t, "names")
		conf := map[string]string{}
		for _, n := range picked {
			conf[randCase(t, n)] = rapid.StringMatching(`[a-z0-9]{1,10}`).Draw(t, "value")
		}
		got := MergeHeaders(id, conf)
		lookup := func(m map[string]string, name string) (string, int) {
			v, n := "", 0
			for k, val := range m {
				if http.CanonicalHeaderKey(k) == http.CanonicalHeaderKey(name) {
					v, n = val, n+1
				}
			}
			return v, n
		}
		for k, v := range conf {
			if g, n := lookup(got, k); n != 1 || g != v {
				t.Fatalf("configured %q=%q lost: got %q (%d entries)", k, v, g, n)
			}
		}
		for dk, dv := range DefaultHeaders(id) {
			_, configured := lookup(conf, dk)
			g, n := lookup(got, dk)
			if configured > 0 {
				continue
			}
			if n != 1 || g != dv[0] {
				t.Fatalf("default %q=%q missing: got %q (%d)", dk, dv[0], g, n)
			}
		}
		for k := range got {
			if _, c := lookup(conf, k); c == 0 {
				if _, d := lookup(flat(DefaultHeaders(id)), k); d == 0 {
					t.Fatalf("unexpected header %q", k)
				}
			}
		}
	})
}

func flat(h http.Header) map[string]string {
	m := map[string]string{}
	for k, v := range h {
		m[k] = v[0]
	}
	return m
}
