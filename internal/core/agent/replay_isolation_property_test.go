package agent

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/anthropic"
	"github.com/dhana0123/bellu-code/internal/core/provider/google"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// isoProviders and isoModels form the pool of recorded and requested
// models. The empty provider stands for messages stored without a model.
var (
	isoProviders = []string{"anthropic", "bedrock", "openai", "openaicompat", "google", ""}
	isoModels    = []string{"m1", "m2"}
)

// isoMsg is one generated assistant message with the blocks it must yield
// when replayed and the secrets it stores.
type isoMsg struct {
	msg     session.MessageWithParts
	replay  []provider.Block // blocks for a matching request
	secrets []string
}

// bodyCapture is a test server that records the last request body and
// answers 400, so each adapter sends its body once and stops.
type bodyCapture struct {
	mu   sync.Mutex
	body string
	srv  *httptest.Server
}

func newBodyCapture() *bodyCapture {
	c := &bodyCapture{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.body = string(b)
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"type":"invalid_request_error","message":"stop"}}`)
	}))
	return c
}

// send streams req through p and returns the body the server received.
func (c *bodyCapture) send(t *rapid.T, p provider.Provider, req provider.Request) string {
	c.mu.Lock()
	c.body = ""
	c.mu.Unlock()
	for _, err := range p.Stream(t.Context(), req) {
		if err != nil {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body == "" {
		t.Fatalf("%s sent no request body", p.ID())
	}
	return c.body
}

// Feature: reasoning-timeline-parity, Property 11: No replay across providers or models
//
// For any history that mixes assistant messages from several provider IDs
// and model IDs: only messages whose provider ID and model ID both equal the
// request's contribute thinking and redacted blocks, the other messages keep
// their text and tool_use blocks, and Text and ToolCalls are the same either
// way. In openai, openaicompat and google request bodies no stored signature
// or redacted data appears, and in anthropic bodies none from a message of
// another provider or model appears.
//
// **Validates: Requirements 6.5, 6.7**
func TestReasoningProperty11NoReplayAcrossProvidersOrModels(t *testing.T) {
	capture := newBodyCapture()
	defer capture.srv.Close()
	url := capture.srv.URL
	key := func() string { return "k" }
	adapters := []struct {
		id string
		p  provider.Provider
	}{
		{"anthropic", anthropic.New(anthropic.Config{BaseURL: url, APIKey: key})},
		{"openai", openai.New(openai.Config{BaseURL: url, APIKey: key})},
		{"openaicompat", openaicompat.New(openaicompat.Config{BaseURL: url, APIKey: key})},
		{"google", google.New(google.Config{BaseURL: url, APIKey: key})},
	}

	rapid.Check(t, func(t *rapid.T) {
		// Secrets carry upper-case markers and a fixed-width counter, so no
		// secret is a substring of another or of the lower-case text.
		secretGen := rapid.StringMatching(`[A-Z0-9+/=]{6,16}`)
		textGen := rapid.StringMatching(`[a-z ]{1,10}`)
		seq, calls := 0, 0

		var msgs []isoMsg
		history := []session.MessageWithParts{
			{Message: session.Message{ID: "u0", Role: session.RoleUser}, Parts: []session.Part{textPart("q")}},
		}
		nMsgs := rapid.IntRange(1, 6).Draw(t, "messages")
		for i := 0; i < nMsgs; i++ {
			prov := rapid.SampledFrom(isoProviders).Draw(t, "prov")
			model := rapid.SampledFrom(isoModels).Draw(t, "model")
			if prov == "" {
				model = ""
			}
			var im isoMsg
			var parts []session.Part
			kept := false // the message needs a text or tool part to be sent
			nParts := rapid.IntRange(1, 7).Draw(t, "parts")
			for j := 0; j < nParts || !kept; j++ {
				kind := rapid.IntRange(0, 4).Draw(t, "kind")
				if j >= nParts {
					kind = 3 // force a text part
				}
				switch kind {
				case 0: // signed thinking
					seq++
					sig := fmt.Sprintf("SIGX%04dQ%s", seq, secretGen.Draw(t, "sig"))
					text := textGen.Draw(t, "think")
					parts = append(parts, reasoningPart(text, sig))
					im.replay = append(im.replay, provider.Block{Kind: provider.BlockThinking, Text: text, Signature: sig})
					im.secrets = append(im.secrets, sig)
				case 1: // redacted thinking
					seq++
					red := fmt.Sprintf("REDX%04dQ%s", seq, secretGen.Draw(t, "red"))
					parts = append(parts, redactedPart(red))
					im.replay = append(im.replay, provider.Block{Kind: provider.BlockRedacted, Data: red})
					im.secrets = append(im.secrets, red)
				case 2: // unsigned thinking: never replayed
					parts = append(parts, reasoningPart(textGen.Draw(t, "unsigned"), ""))
				case 3:
					text := textGen.Draw(t, "text")
					parts = append(parts, textPart(text))
					im.replay = append(im.replay, provider.Block{Kind: provider.BlockText, Text: text})
					kept = true
				default:
					calls++
					id := fmt.Sprintf("c%d", calls)
					parts = append(parts, toolPart(id))
					call := provider.ToolCall{ID: id, Name: "read", Arguments: []byte(`{"path":"a"}`)}
					im.replay = append(im.replay, provider.Block{Kind: provider.BlockToolUse, Call: &call})
					kept = true
				}
			}
			im.msg = assistantMsg(prov, model, parts...)
			im.msg.Message.ID = fmt.Sprintf("a%d", i)
			msgs = append(msgs, im)
			history = append(history, im.msg)
		}
		history = append(history, session.MessageWithParts{
			Message: session.Message{ID: "u1", Role: session.RoleUser}, Parts: []session.Part{textPart("next")},
		})

		// Blocks: every requested provider and model in the pool.
		for _, reqProv := range isoProviders[:len(isoProviders)-1] {
			for _, reqModel := range isoModels {
				req, err := BuildRequest(RequestInput{Model: reqProv + "/" + reqModel, History: history})
				if err != nil {
					t.Fatal(err)
				}
				var got []provider.Message
				for _, m := range req.Messages {
					if m.Role == provider.RoleAssistant {
						got = append(got, m)
					}
				}
				if len(got) != len(msgs) {
					t.Fatalf("%s/%s: %d assistant messages, want %d", reqProv, reqModel, len(got), len(msgs))
				}
				for i, im := range msgs {
					same := appendAssistant(nil, im.msg, im.msg.Message.ProviderID, im.msg.Message.ModelID)[0]
					if got[i].Text != same.Text || !reflect.DeepEqual(got[i].ToolCalls, same.ToolCalls) {
						t.Fatalf("%s/%s msg %d: Text/ToolCalls differ from the replayed message:\n%+v\n%+v", reqProv, reqModel, i, got[i], same)
					}
					want := im.replay
					if im.msg.Message.ProviderID != reqProv || im.msg.Message.ModelID != reqModel {
						want = nil
						for _, b := range im.replay {
							if b.Kind == provider.BlockText || b.Kind == provider.BlockToolUse {
								want = append(want, b)
							}
						}
					}
					if !reflect.DeepEqual(got[i].Blocks, want) {
						t.Fatalf("%s/%s msg %d (recorded %s/%s): blocks = %+v\nwant %+v",
							reqProv, reqModel, i, im.msg.Message.ProviderID, im.msg.Message.ModelID, got[i].Blocks, want)
					}
				}
			}
		}

		// Bodies: the adapters with an HTTP request body.
		for _, a := range adapters {
			reqProv, p := a.id, a.p
			reqModel := rapid.SampledFrom(isoModels).Draw(t, "reqModel")
			req, err := BuildRequest(RequestInput{Model: reqProv + "/" + reqModel, History: history})
			if err != nil {
				t.Fatal(err)
			}
			body := capture.send(t, p, req)
			for _, im := range msgs {
				matching := im.msg.Message.ProviderID == reqProv && im.msg.Message.ModelID == reqModel
				if reqProv == "anthropic" && matching {
					continue // replayed on purpose (Property 10)
				}
				for _, s := range im.secrets {
					if strings.Contains(body, s) {
						t.Fatalf("%s/%s body contains secret %q of a %s/%s message:\n%s",
							reqProv, reqModel, s, im.msg.Message.ProviderID, im.msg.Message.ModelID, body)
					}
				}
			}
		}
	})
}
