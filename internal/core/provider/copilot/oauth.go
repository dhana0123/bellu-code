package copilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/credential"
)

// ClientID is the GitHub OAuth app id used for the device flow. It is the
// same app the reference implementation uses.
const ClientID = "Ov23li8tweQw6odWQebz"

const (
	deviceScope         = "read:user"
	userAPIVersion      = "2025-04-01"
	deviceGrantType     = "urn:ietf:params:oauth:grant-type:device_code"
	defaultSafetyMargin = 3 * time.Second
)

// Metadata keys stored with the credential.
const (
	MetaEnterpriseURL = "enterpriseUrl"
	MetaAPIEndpoint   = "apiEndpoint"
)

// OAuthOptions configures the device flow.
type OAuthOptions struct {
	// EnterpriseURL is a GitHub Enterprise domain or URL; empty means github.com.
	EnterpriseURL string
	ClientID      string        // defaults to ClientID
	UserAgent     string        // defaults to DefaultUserAgent
	SafetyMargin  time.Duration // added to every poll wait; defaults to 3s, negative means none
	Client        *http.Client  // defaults to http.DefaultClient

	// URL overrides, used by tests. Empty values derive from the domain.
	DeviceURL string
	TokenURL  string
	UserURL   string
}

// Device is a started device authorization. Show URL and UserCode to the
// user, then call Poll.
type Device struct {
	URL      string // verification URI
	UserCode string
	Interval time.Duration

	opts       OAuthOptions
	deviceCode string
}

// Instructions returns the text that tells the user which code to enter.
func (d *Device) Instructions() string { return "Enter code: " + d.UserCode }

func (o OAuthOptions) withDefaults() OAuthOptions {
	if o.ClientID == "" {
		o.ClientID = ClientID
	}
	if o.UserAgent == "" {
		o.UserAgent = DefaultUserAgent
	}
	if o.SafetyMargin == 0 {
		o.SafetyMargin = defaultSafetyMargin
	} else if o.SafetyMargin < 0 {
		o.SafetyMargin = 0
	}
	if o.Client == nil {
		o.Client = http.DefaultClient
	}
	domain := "github.com"
	if o.EnterpriseURL != "" {
		domain = normalizeDomain(o.EnterpriseURL)
	}
	if o.DeviceURL == "" {
		o.DeviceURL = "https://" + domain + "/login/device/code"
	}
	if o.TokenURL == "" {
		o.TokenURL = "https://" + domain + "/login/oauth/access_token"
	}
	if o.UserURL == "" {
		o.UserURL = userURL(o.EnterpriseURL)
	}
	return o
}

func normalizeDomain(in string) string {
	in = strings.TrimSpace(in)
	in = strings.TrimPrefix(in, "https://")
	in = strings.TrimPrefix(in, "http://")
	return strings.TrimRight(in, "/")
}

func userURL(enterprise string) string {
	if enterprise != "" {
		return "https://api." + normalizeDomain(enterprise) + "/copilot_internal/user"
	}
	return "https://api.github.com/copilot_internal/user"
}

// StartDevice requests a device code.
func StartDevice(ctx context.Context, opts OAuthOptions) (*Device, error) {
	opts = opts.withDefaults()
	var out struct {
		VerificationURI string `json:"verification_uri"`
		UserCode        string `json:"user_code"`
		DeviceCode      string `json:"device_code"`
		Interval        int    `json:"interval"`
	}
	err := postJSON(ctx, opts, opts.DeviceURL, map[string]string{
		"client_id": opts.ClientID, "scope": deviceScope,
	}, &out)
	if err != nil {
		return nil, fmt.Errorf("copilot: start device authorization: %w", err)
	}
	if out.DeviceCode == "" || out.UserCode == "" || out.VerificationURI == "" {
		return nil, errors.New("copilot: device authorization response is incomplete")
	}
	if out.Interval < 1 {
		out.Interval = 1
	}
	return &Device{
		URL: out.VerificationURI, UserCode: out.UserCode,
		Interval: time.Duration(out.Interval) * time.Second,
		opts:     opts, deviceCode: out.DeviceCode,
	}, nil
}

// Poll waits for the user to authorize and returns the credential to store.
// It honours authorization_pending and slow_down, and fails when the code
// expires, is denied, or ctx ends. An account without Copilot access is
// rejected; a failed entitlement lookup is not.
func (d *Device) Poll(ctx context.Context) (credential.Credential, error) {
	wait := d.Interval
	for {
		var tok struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
			Interval    int    `json:"interval"`
		}
		err := postJSON(ctx, d.opts, d.opts.TokenURL, map[string]string{
			"client_id": d.opts.ClientID, "device_code": d.deviceCode, "grant_type": deviceGrantType,
		}, &tok)
		if err != nil {
			return credential.Credential{}, fmt.Errorf("copilot: poll device authorization: %w", err)
		}
		switch {
		case tok.AccessToken != "":
			return d.finish(ctx, tok.AccessToken)
		case tok.Error == "authorization_pending":
		case tok.Error == "slow_down":
			if tok.Interval > 0 {
				wait = time.Duration(tok.Interval) * time.Second
			} else {
				wait += 5 * time.Second
			}
		default:
			msg := "copilot: device authorization failed"
			if tok.Error != "" {
				msg += ": " + tok.Error
			}
			return credential.Credential{}, errors.New(msg)
		}
		t := time.NewTimer(wait + d.opts.SafetyMargin)
		select {
		case <-ctx.Done():
			t.Stop()
			return credential.Credential{}, ctx.Err()
		case <-t.C:
		}
	}
}

type userInfo struct {
	ChatEnabled         *bool `json:"chat_enabled"`
	CanSignupForLimited bool  `json:"can_signup_for_limited"`
	Endpoints           struct {
		API string `json:"api"`
	} `json:"endpoints"`
}

func (d *Device) finish(ctx context.Context, access string) (credential.Credential, error) {
	cred := credential.Credential{
		Type:    credential.TypeOAuth,
		Access:  credential.Secret(access),
		Refresh: credential.Secret(access), // GitHub device tokens do not expire; the token is its own refresh value
	}
	meta := map[string]string{}
	if d.opts.EnterpriseURL != "" {
		meta[MetaEnterpriseURL] = normalizeDomain(d.opts.EnterpriseURL)
	}
	if u, err := fetchUser(ctx, d.opts, access); err == nil {
		if msg := entitlementError(u); msg != "" {
			return credential.Credential{}, errors.New(msg)
		}
		if api := strings.TrimRight(u.Endpoints.API, "/"); api != "" {
			meta[MetaAPIEndpoint] = api
		}
	} else if ctx.Err() != nil {
		return credential.Credential{}, ctx.Err()
	}
	if len(meta) > 0 {
		cred.Metadata = meta
	}
	return cred, nil
}

func fetchUser(ctx context.Context, o OAuthOptions, token string) (userInfo, error) {
	var u userInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.UserURL, nil)
	if err != nil {
		return u, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", o.UserAgent)
	req.Header.Set("X-GitHub-Api-Version", userAPIVersion)
	resp, err := o.Client.Do(req)
	if err != nil {
		return u, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return u, fmt.Errorf("status %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u)
	return u, err
}

// entitlementError returns a message when GitHub says the account cannot use
// Copilot chat, and "" otherwise (including when chat_enabled is absent).
func entitlementError(u userInfo) string {
	if u.ChatEnabled == nil || *u.ChatEnabled {
		return ""
	}
	if u.CanSignupForLimited {
		return "This GitHub account is not signed up for GitHub Copilot. Sign up for Copilot Free at https://github.com/features/copilot/plans and connect again."
	}
	return "This GitHub account does not have GitHub Copilot access. It needs an active Copilot subscription or a seat assigned by an organization."
}

// Login runs the whole flow and stores the credential for ProviderID. show is
// called once with the verification URL and instructions.
func Login(ctx context.Context, store *credential.Store, opts OAuthOptions, show func(url, instructions string)) error {
	dev, err := StartDevice(ctx, opts)
	if err != nil {
		return err
	}
	if show != nil {
		show(dev.URL, dev.Instructions())
	}
	cred, err := dev.Poll(ctx)
	if err != nil {
		return err
	}
	return store.Set(ProviderID, cred)
}

func postJSON(ctx context.Context, o OAuthOptions, url string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", o.UserAgent)
	resp, err := o.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("request failed: %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
