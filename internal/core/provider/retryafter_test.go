package provider

import (
	"net/http"
	"testing"
	"time"
)

func TestRetryAfterHeader(t *testing.T) {
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	for name, tc := range map[string]struct {
		h    http.Header
		want time.Duration
	}{
		"seconds": {http.Header{"Retry-After": {"7"}}, 7 * time.Second},
		"ms":      {http.Header{"Retry-After-Ms": {"1500"}, "Retry-After": {"9"}}, 1500 * time.Millisecond},
		"date":    {http.Header{"Retry-After": {now.Add(time.Minute).Format(http.TimeFormat)}}, time.Minute},
		"past":    {http.Header{"Retry-After": {now.Add(-time.Minute).Format(http.TimeFormat)}}, 0},
		"garbage": {http.Header{"Retry-After": {"soon"}}, 0},
		"none":    {http.Header{}, 0},
	} {
		if got := FromStatus("p", "m", 429, "").WithRetryAfter(tc.h, now).RetryAfter; got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
