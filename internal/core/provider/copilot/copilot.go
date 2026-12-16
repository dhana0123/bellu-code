// Package copilot is the GitHub Copilot provider. The user signs in with the
// GitHub device flow (oauth.go); the token is kept in core/credential and sent
// to the Copilot chat completions endpoint, which speaks the OpenAI-compatible
// wire format handled by package openaicompat.
//
// Only the /chat/completions route is used. Models that Copilot serves only on
// /responses or /v1/messages are not reachable through this adapter.
package copilot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// ProviderID is the provider id of GitHub Copilot.
const ProviderID = "github-copilot"

// DefaultBaseURL is the Copilot API for github.com accounts.
const DefaultBaseURL = "https://api.githubcopilot.com"

// DefaultUserAgent is sent when Config.UserAgent is empty.
const DefaultUserAgent = "bellu-code"

const apiVersion = "2026-08-01"

// Config configures the Copilot provider.
type Config struct {
	Store       *credential.Store // required; holds the OAuth credential under ProviderID
	BaseURL     string            // overrides the endpoint derived from the credential
	UserAgent   string            // defaults to DefaultUserAgent
	IdleTimeout time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client      *http.Client      // optional base client
}

// Provider is the GitHub Copilot provider.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New returns the Copilot provider.
func New(cfg Config) *Provider {
	if cfg.UserAgent == "" {
		cfg.UserAgent = DefaultUserAgent
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = provider.DefaultStreamIdleTimeout
	}
	base := cfg.Client
	if base == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = cfg.IdleTimeout
		base = &http.Client{Transport: tr}
	}
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c := *base
	c.Transport = headerTransport{next: rt, userAgent: cfg.UserAgent}
	return &Provider{cfg: cfg, client: &c}
}

func (p *Provider) ID() string             { return ProviderID }
func (p *Provider) NeedsCredentials() bool { return true }

// BaseURL returns the API base URL for credential c.
func BaseURL(c credential.Credential) string {
	if e := c.Metadata[MetaAPIEndpoint]; e != "" {
		return strings.TrimRight(e, "/")
	}
	if e := c.Metadata[MetaEnterpriseURL]; e != "" {
		return "https://copilot-api." + normalizeDomain(e)
	}
	return DefaultBaseURL
}

// Stream sends req to the Copilot chat completions endpoint.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		var cred credential.Credential
		ok := false
		if p.cfg.Store != nil {
			var err error
			cred, ok, err = p.cfg.Store.Get(ProviderID)
			if err != nil {
				yield(nil, provider.NewError(ProviderID, req.Model, 0, provider.KindAuth, err.Error()))
				return
			}
		}
		token := cred.Refresh.Reveal()
		if token == "" {
			token = cred.Access.Reveal()
		}
		if !ok || token == "" {
			yield(nil, provider.NewError(ProviderID, req.Model, 0, provider.KindAuth,
				"GitHub Copilot is not connected; sign in with the device flow"))
			return
		}
		base := p.cfg.BaseURL
		if base == "" {
			base = BaseURL(cred)
		}
		inner := openaicompat.New(openaicompat.Config{
			ID:          ProviderID,
			BaseURL:     base,
			APIKey:      func() string { return token },
			RequireKey:  true,
			IdleTimeout: p.cfg.IdleTimeout,
			Client:      p.client,
		})
		for part, err := range inner.Stream(ctx, req) {
			if !yield(part, err) {
				return
			}
		}
	}
}

// headerTransport adds the Copilot client headers. The initiator header
// depends on the request body, so it is computed per request.
type headerTransport struct {
	next      http.RoundTripper
	userAgent string
}

func (t headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Header.Set("User-Agent", t.userAgent)
	r2.Header.Set("Openai-Intent", "conversation-edits")
	r2.Header.Set("X-GitHub-Api-Version", apiVersion)
	if r2.Header.Get("X-Interaction-Type") == "" {
		r2.Header.Set("X-Interaction-Type", "conversation-agent")
	}
	if r2.Header.Get("x-initiator") == "" {
		var body []byte
		if r.Body != nil && r.GetBody != nil {
			if rc, err := r.GetBody(); err == nil {
				body, _ = io.ReadAll(rc)
				rc.Close()
			}
		}
		if agentInitiated(body) {
			r2.Header.Set("x-initiator", "agent")
		} else {
			r2.Header.Set("x-initiator", "user")
		}
	}
	return t.next.RoundTrip(r2)
}

// agentInitiated reports whether a chat completions body continues an agent
// turn: the last message is not from the user, or follows a tool message.
func agentInitiated(body []byte) bool {
	var b struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	if len(bytes.TrimSpace(body)) == 0 || json.Unmarshal(body, &b) != nil || len(b.Messages) == 0 {
		return false
	}
	n := len(b.Messages)
	if b.Messages[n-1].Role != "user" {
		return true
	}
	return n >= 2 && b.Messages[n-2].Role == "tool"
}
