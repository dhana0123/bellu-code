package vulnsource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/config"
)

// p11Keys and p11URLs count writes; the Test path must make none.
type p11Keys struct{ writes atomic.Int32 }

func (k *p11Keys) Get(context.Context) (config.Secret, bool, error) { return "", false, nil }
func (k *p11Keys) Put(context.Context, config.Secret) error         { k.writes.Add(1); return nil }
func (k *p11Keys) Delete(context.Context) error                     { k.writes.Add(1); return nil }

type p11URLs struct{ writes atomic.Int32 }

func (u *p11URLs) Get(context.Context) (string, bool, error) { return "", false, nil }
func (u *p11URLs) Set(context.Context, string) error         { u.writes.Add(1); return nil }
func (u *p11URLs) Clear(context.Context) error               { u.writes.Add(1); return nil }

var p11Codes = map[string]bool{
	CodeURLInvalid: true, CodeUnreachable: true, CodeTimeout: true,
	CodeKeyRejected: true, CodeIncompatibleResponse: true,
}

func p11Check(t *rapid.T, res TestResult, wantOK bool, want string) {
	if res.OK != wantOK {
		t.Fatalf("OK=%v want %v (code %q)", res.OK, wantOK, res.Code)
	}
	if res.OK {
		if res.Code != "" {
			t.Fatalf("OK result carries code %q", res.Code)
		}
		return
	}
	if !p11Codes[res.Code] {
		t.Fatalf("code %q is not one of the five", res.Code)
	}
	if want != "" && res.Code != want {
		t.Fatalf("code %q want %q", res.Code, want)
	}
}

// Feature: onboarding-and-vuln-sources, Property 11: Test result is exactly one code
// Validates: Requirements 9.2
func TestProperty11_TestResultIsExactlyOneCode(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kind := rapid.SampledFrom([]string{
			"refused", "hang", "401", "403", "429", "5xx",
			"unparseable", "wrong_shape", "valid",
		}).Draw(t, "kind")
		key := rapid.StringMatching(`[A-Za-z0-9_-]{8,40}`).Draw(t, "key")
		status5 := rapid.IntRange(500, 599).Draw(t, "status5")

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			switch kind {
			case "hang":
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
			case "401":
				w.WriteHeader(401)
			case "403":
				w.WriteHeader(403)
			case "429":
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(429)
			case "5xx":
				w.WriteHeader(status5)
			case "unparseable":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte("<html>not json"))
			case "wrong_shape":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"graph":{"version":"1"},"hello":"world"}`))
			default:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"graph":{"version":"1"},"items":[],"nextCursor":""}`))
			}
		}))
		url := srv.URL
		if kind == "refused" {
			srv.Close()
		} else {
			defer srv.Close()
		}

		keys, urls := &p11Keys{}, &p11URLs{}
		og := NewOwnGraph(keys, urls, nil)
		ctx := context.Background()
		if kind == "hang" {
			// A shorter parent deadline stands in for the 10 s budget.
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 150*time.Millisecond)
			defer cancel()
		}
		res := og.Test(ctx, url, key)

		switch kind {
		case "valid":
			p11Check(t, res, true, "")
		case "hang":
			p11Check(t, res, false, CodeTimeout)
		case "refused":
			p11Check(t, res, false, CodeUnreachable)
		case "401", "403":
			p11Check(t, res, false, CodeKeyRejected)
		case "429", "5xx":
			p11Check(t, res, false, CodeUnreachable)
		default:
			p11Check(t, res, false, CodeIncompatibleResponse)
		}
		if keys.writes.Load() != 0 || urls.writes.Load() != 0 {
			t.Fatalf("Test wrote to storage: keys=%d urls=%d", keys.writes.Load(), urls.writes.Load())
		}
	})
}

// Feature: onboarding-and-vuln-sources, Property 11: Test result is exactly one code
// (invalid URLs give url_invalid and zero upstream requests)
// Validates: Requirements 9.2
func TestProperty11_InvalidURLMakesNoRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	rapid.Check(t, func(t *rapid.T) {
		before := hits.Load()
		host := srv.Listener.Addr().String()
		bad := rapid.OneOf(
			rapid.Just(""),
			rapid.Just("   "),
			rapid.Just("not a url"),
			rapid.Just("ftp://"+host),
			rapid.Just("http://example.com/graph"),
			rapid.Just("http://10.0.0.1/graph"),
			rapid.Just("https://user:pw@example.com"),
			rapid.Just("http://"+host+"?q=1"),
			rapid.Just("http://"+host+"#frag"),
			rapid.Just("http://"),
			rapid.StringMatching(`[a-z ]{0,20}`),
			rapid.Map(rapid.IntRange(config.MaxGraphURLLen, config.MaxGraphURLLen+50), func(n int) string {
				b := make([]byte, n)
				for i := range b {
					b[i] = 'a'
				}
				return "http://" + host + "/" + string(b)
			}),
		).Draw(t, "url")
		keys, urls := &p11Keys{}, &p11URLs{}
		res := NewOwnGraph(keys, urls, nil).Test(context.Background(), bad, "key-12345678")
		p11Check(t, res, false, CodeURLInvalid)
		if hits.Load() != before {
			t.Fatalf("invalid URL %q reached the upstream", bad)
		}
		if keys.writes.Load() != 0 || urls.writes.Load() != 0 {
			t.Fatal("storage written")
		}
	})
}
