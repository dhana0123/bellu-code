package agent_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// secretRoutes are the session routes that answer stored messages or parts
// as JSON.
var secretRoutes = []string{"message.list", "session.export", "session.model_messages", "session.get"}

// Feature: reasoning-timeline-parity, Property 9: Secrets never leave the backend
//
// For random reasoning parts with non-empty signatures and redacted data, no
// bus event and no JSON response of the session message routes contains a
// signature or redacted data as a substring.
//
// **Validates: Requirements 5.10**
func TestReasoningProperty9SecretsNeverLeaveBackend(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		// Secrets use upper case and a marker; reasoning and reply text use
		// lower case only, so a match can only come from a leak.
		secretGen := rapid.StringMatching(`[A-Z0-9+/=]{8,24}`)
		textGen := rapid.StringMatching(`[a-z ]{1,12}`)
		var parts []provider.Part
		var secrets []string
		n := rapid.IntRange(1, 6).Draw(t, "blocks")
		for i := 0; i < n; i++ {
			switch rapid.IntRange(0, 2).Draw(t, "kind") {
			case 0: // signed thinking block
				sig := "SIGQ" + secretGen.Draw(t, "sig")
				parts = append(parts, provider.ReasoningDelta{Text: textGen.Draw(t, "text")}, provider.ReasoningEnd{Signature: sig})
				secrets = append(secrets, sig)
			case 1: // redacted thinking block
				red := "REDQ" + secretGen.Draw(t, "red")
				parts = append(parts, provider.RedactedReasoning{Data: red})
				secrets = append(secrets, red)
			default: // unsigned thinking block
				parts = append(parts, provider.ReasoningDelta{Text: textGen.Draw(t, "text")}, provider.ReasoningEnd{})
			}
		}
		parts = append(parts, provider.TextDelta{Text: textGen.Draw(t, "reply")}, provider.Finish{Reason: provider.FinishStop})

		r, st, bus, sid := setup(tt, fake.New(fake.Turn{Parts: parts}))
		sub := bus.Subscribe()
		defer sub.Close()
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			t.Fatal(err)
		}
		evs := drain(tt, sub)
		waitIdle(tt, r)

		// The secrets are stored, so the check below is not vacuous.
		stored, _ := reasoningParts(tt, st, sid)
		have := map[string]bool{}
		for _, p := range stored {
			if p.Secret != nil {
				have[p.Secret.Signature], have[p.Secret.RedactedData] = true, true
			}
		}
		for _, s := range secrets {
			if !have[s] {
				t.Fatalf("secret %q not stored", s)
			}
		}

		check := func(where, raw string) {
			for _, s := range secrets {
				if strings.Contains(raw, s) {
					t.Fatalf("%s leaks %q: %s", where, s, raw)
				}
			}
		}
		for _, ev := range evs {
			check("event "+ev.Type, string(ev.Data))
		}
		for _, ev := range bus.Snapshot() {
			check("snapshot "+ev.Type, string(ev.Data))
		}

		h := httpapi.NewCore(httpapi.Deps{Store: st, Bus: bus}).Handlers()
		for _, op := range secretRoutes {
			req := httptest.NewRequest(http.MethodGet, "/api/session/"+sid, nil)
			req.SetPathValue("id", sid)
			w := httptest.NewRecorder()
			if err := h[op](w, req); err != nil {
				t.Fatalf("%s: %v", op, err)
			}
			if w.Code != http.StatusOK {
				t.Fatalf("%s: status %d: %s", op, w.Code, w.Body)
			}
			check("route "+op, w.Body.String())
		}
	})
}
