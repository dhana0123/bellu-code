package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// ---- Property 16 ----

// secretAlphabet includes regex and shell metacharacters. No whitespace, so
// values survive header trimming.
const secretAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.*+?()[]{}|\\^$-_/:;,@!~#%&='\"<>"

func genSecrets(t *rapid.T) []string {
	n := rapid.IntRange(1, 4).Draw(t, "nSecrets")
	seen := map[string]bool{}
	var out []string
	for i := 0; i < n; i++ {
		runes := rapid.SliceOfN(rapid.SampledFrom([]rune(secretAlphabet)), 8, 24).Draw(t, "secret")
		s := string(runes)
		if seen[s] || strings.Contains(redacted, s) {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		out = append(out, "Zx9.*+?()[]{}|Qw")
	}
	return out
}

// Feature: opencode-parity-gaps, Property 16: No secret in harness output
// **Validates: Requirements 17.3, 17.9**
func TestProperty16_NoSecretInHarnessOutput(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		secrets := genSecrets(rt)
		pick := func(label string) string {
			return rapid.SampledFrom(secrets).Draw(rt, label)
		}
		hdrSecret, qrySecret, bodySecret, respSecret := pick("h"), pick("q"), pick("b"), pick("r")

		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			_, _ = fmt.Fprintf(w, "data: {\"echo\":%q}\n\ndata: plain %s tail\n\n", respSecret, respSecret)
		}))
		defer upstream.Close()

		p, err := NewProxy(upstream.URL, secrets)
		if err != nil {
			rt.Fatal(err)
		}
		if err := p.Start(); err != nil {
			rt.Fatal(err)
		}
		defer p.Close()

		// The body is JSON, so the secret reaches the proxy in its JSON-escaped form.
		bodyJSON, _ := json.Marshal(map[string]any{
			"model": "m", "text": "pre " + bodySecret + " post",
			"nested": map[string]any{"v": bodySecret},
		})
		q := url.Values{"x": {"a" + qrySecret + "b"}, "key": {qrySecret}}
		req, _ := http.NewRequest("POST", p.BaseURL("bellu")+"/v1/messages?"+q.Encode(), bytes.NewReader(bodyJSON))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+hdrSecret)
		req.Header.Set("X-Custom", "v="+hdrSecret+";")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			rt.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		exs := p.Exchanges("bellu")
		if len(exs) != 1 {
			rt.Fatalf("want 1 exchange, got %d", len(exs))
		}
		rec, _ := json.Marshal(exs[0])
		recText := string(rec) + exs[0].Path + string(exs[0].Body) + string(exs[0].Response)
		for k, v := range exs[0].Headers {
			recText += k + "=" + v + "\n"
		}
		assertNoSecret(rt, "recorded exchange", recText, secrets)

		// Report output, with secrets in every free-text slot.
		leaky := secrets[0]
		results := []CaseResult{
			{Case: Case{Provider: "p", Model: "m"}, Diffs: []Diff{
				{Field: "f", Oracle: "x" + leaky, Bellu: leaky + "y", Severity: SevMismatch}}},
			{Case: Case{Provider: "q", Model: "m"}, Skipped: "failed with " + leaky},
		}
		var buf bytes.Buffer
		WriteReport(&buf, results, secrets)
		assertNoSecret(rt, "report", buf.String(), secrets)

		// Oracle scrub.
		in := OracleInput{KeyEnv: "THE_KEY", Env: map[string]string{"THE_KEY": secrets[0]}}
		for i, s := range secrets[1:] {
			in.Env[fmt.Sprintf("X_TOKEN_%d", i)] = s
		}
		text := "a " + strings.Join(secrets, " | ") + " z"
		assertNoSecret(rt, "oracle scrub", scrub(text, oracleSecrets(in)), secrets)
	})
}

func assertNoSecret(rt *rapid.T, what, text string, secrets []string) {
	rt.Helper()
	for _, s := range secrets {
		forms := map[string]string{"plain": s}
		jb, _ := json.Marshal(s)
		forms["json-escaped"] = string(jb[1 : len(jb)-1])
		forms["base64"] = base64.StdEncoding.EncodeToString([]byte(s))
		for name, f := range forms {
			if name == "base64" {
				continue // never encoded by the harness; kept for documentation
			}
			if strings.Contains(text, f) {
				rt.Fatalf("%s leaks %s form of secret %q", what, name, s)
			}
		}
	}
}

// ---- Property 17 ----

type reqSpec struct {
	reasoning map[string]any // path -> value
	maxField  string
	maxValue  float64
	status    int
	extra     string
}

func (s reqSpec) exchange() Exchange {
	body := map[string]any{"model": "m", "messages": []any{map[string]any{"role": "user", "content": s.extra}}}
	for path, v := range s.reasoning {
		setPath(body, path, v)
	}
	if s.maxField != "" {
		setPath(body, s.maxField, s.maxValue)
	}
	b, _ := json.Marshal(body)
	return Exchange{Method: "POST", Path: "/v1/messages", Body: b, Status: s.status,
		Response: []byte(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n")}
}

func setPath(m map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

var limitValues = []float64{100, 5000, 20000, 50000} // one per limit class

func genReasoningValue() *rapid.Generator[any] {
	return rapid.OneOf(
		rapid.Map(rapid.StringMatching(`[a-z]{1,8}`), func(s string) any { return s }),
		rapid.Map(rapid.IntRange(0, 64000), func(n int) any { return float64(n) }),
		rapid.Map(rapid.Bool(), func(b bool) any { return b }),
		rapid.Map(rapid.IntRange(1, 9), func(n int) any { return map[string]any{"type": "enabled", "budget": float64(n)} }),
	)
}

func genSpec(t *rapid.T, label string) reqSpec {
	s := reqSpec{reasoning: map[string]any{}, status: 200, extra: rapid.StringMatching(`[a-z ]{0,12}`).Draw(t, label+"txt")}
	for _, f := range reasoningFields {
		if rapid.Bool().Draw(t, label+"has"+f) {
			s.reasoning[f] = genReasoningValue().Draw(t, label+"val"+f)
		}
	}
	if rapid.Bool().Draw(t, label+"hasMax") {
		s.maxField = rapid.SampledFrom(maxTokenFields).Draw(t, label+"maxf")
		s.maxValue = rapid.SampledFrom(limitValues).Draw(t, label+"maxv")
	}
	return s
}

func genList(t *rapid.T, label string, first reqSpec) []Exchange {
	out := []Exchange{first.exchange()}
	for i, n := 0, rapid.IntRange(0, 2).Draw(t, label+"more"); i < n; i++ {
		s := genSpec(t, fmt.Sprintf("%s%d", label, i))
		s.status = rapid.SampledFrom([]int{200, 400, 429, 500}).Draw(t, "st")
		out = append(out, s.exchange())
	}
	return out
}

func mismatchOn(diffs []Diff, field string) bool {
	for _, d := range diffs {
		if d.Field == field && d.Severity == SevMismatch {
			return true
		}
	}
	return false
}

// Feature: opencode-parity-gaps, Property 17: Comparison flags reasoning and limit differences
// **Validates: Requirements 17.4, 17.5, 17.7, 17.12**
func TestProperty17_ComparisonFlagsDifferences(t *testing.T) {
	t.Run("deterministic and no mismatch for equal lists", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			a := genList(rt, "a", genSpec(rt, "a0"))
			b := genList(rt, "b", genSpec(rt, "b0"))
			d1 := Compare("m", a, b)
			for i := 0; i < 5; i++ {
				if d2 := Compare("m", a, b); !reflect.DeepEqual(d1, d2) {
					rt.Fatalf("not deterministic:\n%v\n%v", d1, d2)
				}
			}
			if d := Compare("m", a, a); HasMismatch(d) || len(d) != 0 {
				rt.Fatalf("equal lists differ: %v", d)
			}
		})
	})

	t.Run("reasoning field difference", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			base := genSpec(rt, "base")
			f := rapid.SampledFrom(reasoningFields).Draw(rt, "field")
			v := genReasoningValue().Draw(rt, "v")
			other := reqSpec{reasoning: map[string]any{}, maxField: base.maxField, maxValue: base.maxValue, status: 200, extra: base.extra}
			for k, x := range base.reasoning {
				other.reasoning[k] = x
			}
			if old, ok := base.reasoning[f]; ok && reflect.DeepEqual(old, v) {
				delete(other.reasoning, f) // present on one side only
			} else {
				other.reasoning[f] = v
			}
			a, b := []Exchange{base.exchange()}, []Exchange{other.exchange()}
			if !mismatchOn(Compare("m", a, b), f) || !mismatchOn(Compare("m", b, a), f) {
				rt.Fatalf("no mismatch for %s: %v vs %v", f, base.reasoning, other.reasoning)
			}
		})
	})

	t.Run("max-token field or class difference", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			base := genSpec(rt, "base")
			base.maxField = rapid.SampledFrom(maxTokenFields).Draw(rt, "f1")
			base.maxValue = rapid.SampledFrom(limitValues).Draw(rt, "v1")
			other := base
			other.reasoning = base.reasoning
			var want string
			if rapid.Bool().Draw(rt, "changeName") {
				other.maxField = rapid.SampledFrom(maxTokenFields).Draw(rt, "f2")
				if other.maxField == base.maxField {
					rt.Skip("same field")
				}
				want = "max-token field"
			} else {
				other.maxValue = rapid.SampledFrom(limitValues).Draw(rt, "v2")
				if other.maxValue == base.maxValue {
					rt.Skip("same class")
				}
				want = "max-token value class"
			}
			a, b := []Exchange{base.exchange()}, []Exchange{other.exchange()}
			if !mismatchOn(Compare("m", a, b), want) || !mismatchOn(Compare("m", b, a), want) {
				rt.Fatalf("no %q mismatch: %v/%v vs %v/%v", want, base.maxField, base.maxValue, other.maxField, other.maxValue)
			}
		})
	})

	t.Run("first request rejected on one side only", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			base := genSpec(rt, "base")
			rej := base
			rej.status = rapid.SampledFrom([]int{400, 401, 422, 429, 500}).Draw(rt, "rej")
			a, b := []Exchange{base.exchange()}, []Exchange{rej.exchange()}
			if !HasMismatch(Compare("m", a, b)) || !HasMismatch(Compare("m", b, a)) {
				rt.Fatalf("no mismatch for status 200 vs %d", rej.status)
			}
		})
	})
}
