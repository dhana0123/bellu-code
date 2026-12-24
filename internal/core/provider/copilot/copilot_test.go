package copilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func storeWith(t *testing.T, meta map[string]string) *credential.Store {
	t.Helper()
	s := credential.Open(t.TempDir())
	err := s.Set(ProviderID, credential.Credential{
		Type: credential.TypeOAuth, Access: "gho_tok", Refresh: "gho_tok", Metadata: meta,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStreamSendsCopilotHeadersAndToken(t *testing.T) {
	var got http.Header
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, path = r.Header.Clone(), r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(`data: {"choices":[{"delta":{"content":"hi"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n" + "data: [DONE]\n\n"))
	}))
	defer srv.Close()
	p := New(Config{Store: storeWith(t, map[string]string{MetaAPIEndpoint: srv.URL + "/"})})

	var text string
	var fin *provider.Finish
	for part, err := range p.Stream(context.Background(), provider.Request{
		Model:    "gpt-4o",
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "hello"}},
	}) {
		if err != nil {
			t.Fatal(err)
		}
		switch v := part.(type) {
		case provider.TextDelta:
			text += v.Text
		case provider.Finish:
			fin = &v
		}
	}
	if text != "hi" || fin == nil || fin.Reason != provider.FinishStop {
		t.Fatalf("text=%q finish=%v", text, fin)
	}
	if path != "/chat/completions" {
		t.Fatalf("path %q", path)
	}
	for k, want := range map[string]string{
		"Authorization": "Bearer gho_tok", "Openai-Intent": "conversation-edits",
		"X-Github-Api-Version": apiVersion, "X-Initiator": "user", "X-Interaction-Type": "conversation-agent",
	} {
		if got.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, got.Get(k), want)
		}
	}
}

func TestAgentInitiated(t *testing.T) {
	cases := map[string]bool{
		`{"messages":[{"role":"user"}]}`:                                      false,
		`{"messages":[{"role":"user"},{"role":"assistant"}]}`:                 true,
		`{"messages":[{"role":"assistant"},{"role":"tool"},{"role":"user"}]}`: true,
		`{"messages":[]}`: false,
		`{"input":[{"type":"message","role":"user"}]}`:                                       false,
		`{"input":[{"type":"function_call_output"}]}`:                                        true,
		`{"input":[{"type":"function_call_output"},{"type":"message","role":"user"}]}`:       true,
		`{"input":[{"type":"message","role":"assistant"},{"type":"message","role":"user"}]}`: false,
		`not json`: false,
	}
	for body, want := range cases {
		if got := agentInitiated([]byte(body)); got != want {
			t.Errorf("%s: got %v want %v", body, got, want)
		}
	}
}

func TestStreamWithoutCredentialIsAuthError(t *testing.T) {
	p := New(Config{Store: credential.Open(t.TempDir())})
	for _, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
		pe, ok := err.(*provider.Error)
		if !ok || pe.Kind != provider.KindAuth || pe.Retryable {
			t.Fatalf("err = %v", err)
		}
		return
	}
	t.Fatal("no error yielded")
}

func TestBaseURL(t *testing.T) {
	cases := []struct {
		meta map[string]string
		want string
	}{
		{nil, DefaultBaseURL},
		{map[string]string{MetaEnterpriseURL: "co.ghe.com"}, "https://copilot-api.co.ghe.com"},
		{map[string]string{MetaEnterpriseURL: "co.ghe.com", MetaAPIEndpoint: "https://api.business.githubcopilot.com/"}, "https://api.business.githubcopilot.com"},
	}
	for _, c := range cases {
		if got := BaseURL(credential.Credential{Metadata: c.meta}); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func oauthServer(t *testing.T, tokenReplies []string, user string) (*httptest.Server, OAuthOptions) {
	t.Helper()
	var n atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["client_id"] != ClientID || b["scope"] != "read:user" {
			http.Error(w, "bad", 400)
			return
		}
		_, _ = w.Write([]byte(`{"verification_uri":"https://github.com/login/device","user_code":"ABCD-1234","device_code":"dc","interval":1}`))
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["device_code"] != "dc" || b["grant_type"] != deviceGrantType {
			http.Error(w, "bad", 400)
			return
		}
		i := int(n.Add(1)) - 1
		if i >= len(tokenReplies) {
			i = len(tokenReplies) - 1
		}
		_, _ = w.Write([]byte(tokenReplies[i]))
	})
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gho_new" {
			http.Error(w, "no", 401)
			return
		}
		_, _ = w.Write([]byte(user))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, OAuthOptions{
		DeviceURL: srv.URL + "/device", TokenURL: srv.URL + "/token", UserURL: srv.URL + "/user",
		SafetyMargin: -1,
	}
}

func TestDeviceFlowStoresCredential(t *testing.T) {
	_, opts := oauthServer(t, []string{
		`{"error":"authorization_pending"}`,
		`{"access_token":"gho_new"}`,
	}, `{"chat_enabled":true,"endpoints":{"api":"https://api.individual.githubcopilot.com/"}}`)
	store := credential.Open(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var shown string
	if err := Login(ctx, store, opts, func(u, ins string) { shown = u + " " + ins }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shown, "ABCD-1234") {
		t.Fatalf("shown %q", shown)
	}
	c, ok, err := store.Get(ProviderID)
	if err != nil || !ok {
		t.Fatalf("get: %v %v", ok, err)
	}
	if c.Type != credential.TypeOAuth || c.Access.Reveal() != "gho_new" || c.Refresh.Reveal() != "gho_new" {
		t.Fatalf("credential %#v", c)
	}
	if c.Metadata[MetaAPIEndpoint] != "https://api.individual.githubcopilot.com" {
		t.Fatalf("metadata %v", c.Metadata)
	}
}

func TestDeviceFlowRejectsAccountWithoutCopilot(t *testing.T) {
	_, opts := oauthServer(t, []string{`{"access_token":"gho_new"}`}, `{"chat_enabled":false}`)
	store := credential.Open(t.TempDir())
	err := Login(context.Background(), store, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "does not have GitHub Copilot access") {
		t.Fatalf("err = %v", err)
	}
	if store.HasCredentials(ProviderID) {
		t.Fatal("credential stored for denied account")
	}
}

func TestDeviceFlowFailsOnDenied(t *testing.T) {
	_, opts := oauthServer(t, []string{`{"error":"access_denied"}`}, `{}`)
	err := Login(context.Background(), credential.Open(t.TempDir()), opts, nil)
	if err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeviceFlowStopsOnContextCancel(t *testing.T) {
	_, opts := oauthServer(t, []string{`{"error":"authorization_pending"}`}, `{}`)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := Login(ctx, credential.Open(t.TempDir()), opts, nil)
	if err != context.DeadlineExceeded {
		t.Fatalf("err = %v", err)
	}
}

// GPT-5 models go to /responses with the same token and Copilot headers; the
// others stay on /chat/completions.
func TestStreamRoutesByModel(t *testing.T) {
	var got http.Header
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, path = r.Header.Clone(), r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		if r.URL.Path == "/responses" {
			_, _ = w.Write([]byte(`data: {"type":"response.output_text.delta","delta":"hi"}` + "\n\n" +
				`data: {"type":"response.completed","response":{"output":[]}}` + "\n\n"))
			return
		}
		_, _ = w.Write([]byte(`data: {"choices":[{"delta":{"content":"hi"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n" + "data: [DONE]\n\n"))
	}))
	defer srv.Close()
	p := New(Config{Store: storeWith(t, map[string]string{MetaAPIEndpoint: srv.URL})})
	for model, want := range map[string]string{"gpt-5": "/responses", "gpt-4.1": "/chat/completions", "gpt-5-mini": "/chat/completions"} {
		for _, err := range p.Stream(context.Background(), provider.Request{
			Model:    model,
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "hello"}},
		}) {
			if err != nil {
				t.Fatalf("%s: %v", model, err)
			}
		}
		if path != want {
			t.Errorf("%s: path %q, want %q", model, path, want)
		}
		if got.Get("Authorization") != "Bearer gho_tok" || got.Get("X-Initiator") != "user" || got.Get("Openai-Intent") != "conversation-edits" {
			t.Errorf("%s: headers %v", model, got)
		}
	}
}
