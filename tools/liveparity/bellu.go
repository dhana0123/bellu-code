package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Provider redirection (Req 17.2). providers.<id>.endpoint, read live from
// the config, replaces the base URL of the dedicated anthropic, openai, google,
// openrouter and xai adapters and of catalog-routed providers (deepseek, groq,
// ...), so every provider of the default cases can be pointed at the proxy.
var redirectableProviders = map[string]bool{
	"anthropic": true, "openai": true, "google": true, "openrouter": true,
	"xai": true, "deepseek": true, "groq": true,
}

// ModelsDevURL is the catalog both sides read.
const ModelsDevURL = "https://models.dev/api.json"

// ErrNotRedirectable is returned when Bellu cannot send a provider's requests to the proxy.
var ErrNotRedirectable = errors.New("provider base URL is not configurable in bellu")

// Redirectable reports whether providers.<id>.endpoint redirects provider id.
func Redirectable(provider string) bool { return redirectableProviders[provider] }

// BelluOptions describes one Bellu run.
type BelluOptions struct {
	Root     string // repository root, used to build when Binary is empty
	Binary   string // path of a built bellu binary; built into WorkDir when empty
	Provider string
	Model    string
	Prompt   string
	Effort   string
	KeyEnv   string // environment variable holding the API key
	Key      string // key to use instead of the KeyEnv value (fake mode)
	BaseURL  string // proxy URL for the bellu side
	Fixture  string // directory copied into the project dir; may be empty
	Timeout  time.Duration
}

// BelluResult is what a run read back from the server.
type BelluResult struct {
	SessionID string
	Messages  json.RawMessage // GET /api/session/{id}/message, data field
}

// BuildBellu compiles ./cmd/bellu into out.
func BuildBellu(ctx context.Context, root, out string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, "./cmd/bellu")
	cmd.Dir = root
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build bellu: %v: %s", err, tail(string(b), 400))
	}
	return nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// BelluConfig is the BELLU_CONFIG_CONTENT of a run: the provider endpoint
// at baseURL, read allowed, and the models.dev catalog.
func BelluConfig(providerID, baseURL string) map[string]any {
	return map[string]any{
		"providers": map[string]any{providerID: map[string]any{"endpoint": baseURL}},
		// OpenCode runs with --auto; Bellu asks before reading by default,
		// and nobody answers the ask in a harness run, so the turn stalled
		// after its first read call.
		"permissions": map[string]any{"read": "allow"},
		// The bundled snapshot has only the dedicated providers; OpenCode
		// reads models.dev, so Bellu reads it too (deepseek and groq live there).
		"endpoints": map[string]any{"catalog": ModelsDevURL},
	}
}

// RunBellu starts `bellu serve` on a temporary data dir with the provider
// endpoint pointed at o.BaseURL, runs the prompt over HTTP and returns the
// stored messages. The API key is read from the environment, sent over a
// request body, and never printed.
func RunBellu(ctx context.Context, o BelluOptions) (*BelluResult, error) {
	if !Redirectable(o.Provider) {
		return nil, fmt.Errorf("%w: %s", ErrNotRedirectable, o.Provider)
	}
	key := o.Key
	if key == "" {
		key = os.Getenv(o.KeyEnv)
	}
	if key == "" {
		return nil, fmt.Errorf("no %s", o.KeyEnv)
	}
	if o.Timeout <= 0 {
		o.Timeout = 3 * time.Minute
	}
	work, err := os.MkdirTemp("", "liveparity-bellu-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	project := filepath.Join(work, "project")
	home := filepath.Join(work, "home")
	for _, d := range []string{project, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if o.Fixture != "" {
		if b, err := exec.Command("cp", "-r", o.Fixture+"/.", project).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("copy fixture: %v: %s", err, b)
		}
	}
	bin := o.Binary
	if bin == "" {
		bin = filepath.Join(work, "bellu")
		if err := BuildBellu(ctx, o.Root, bin); err != nil {
			return nil, err
		}
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	cfg, _ := json.Marshal(BelluConfig(o.Provider, o.BaseURL))
	logf, err := os.Create(filepath.Join(work, "server.log"))
	if err != nil {
		return nil, err
	}
	defer logf.Close()
	srvCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(srvCtx, bin, "serve", "--hostname", "127.0.0.1", "--port", strconv.Itoa(port))
	cmd.Dir = project
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"XDG_DATA_HOME="+filepath.Join(home, ".local/share"),
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"BELLU_CONFIG_CONTENT="+string(cfg),
	)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { stop(); _ = cmd.Wait() }()

	c := &belluClient{base: "http://127.0.0.1:" + strconv.Itoa(port), http: &http.Client{Timeout: 30 * time.Second}}
	if err := c.waitUp(ctx, 30*time.Second); err != nil {
		b, _ := os.ReadFile(filepath.Join(work, "server.log"))
		return nil, fmt.Errorf("%v: %s", err, redactKey(tail(string(b), 400), key))
	}
	res, err := c.run(ctx, o, key)
	if err != nil {
		b, _ := os.ReadFile(filepath.Join(work, "server.log"))
		if t := strings.TrimSpace(redactKey(tail(string(b), 600), key)); t != "" {
			err = fmt.Errorf("%v; server log: %s", err, t)
		}
	}
	return res, err
}

func redactKey(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, redacted)
}

type belluClient struct {
	base string
	http *http.Client
}

func (c *belluClient) do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

func (c *belluClient) waitUp(ctx context.Context, d time.Duration) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if code, _, err := c.do(ctx, http.MethodGet, "/api/info", nil); err == nil && code == 200 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return errors.New("bellu serve did not start")
}

// CatalogWait bounds the wait for the models.dev catalog.
var CatalogWait = 60 * time.Second

// catalogOnlyProvider has models only once the models.dev catalog has
// loaded; the bundled snapshot carries the dedicated providers alone.
const catalogOnlyProvider = "deepseek"

// waitCatalog waits until the server serves the models.dev catalog, which it
// fetches after it starts listening. Until then a dedicated provider resolves
// reasoning from the bundled snapshot, which has no reasoning options (a
// Gemini 2.5 budget model then got thinkingLevel), and catalog providers
// (deepseek, groq) are unknown.
func (c *belluClient) waitCatalog(ctx context.Context, d time.Duration) error {
	deadline := time.Now().Add(d)
	for {
		if code, b, err := c.do(ctx, http.MethodGet, "/api/model?provider="+catalogOnlyProvider, nil); err == nil && code == 200 {
			var ms []json.RawMessage
			if json.Unmarshal(unwrap(b), &ms) == nil && len(ms) > 0 {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("models.dev catalog not loaded after %s (it needs network)", d)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// unwrap returns .data when the body is an envelope, else the body.
func unwrap(b []byte) json.RawMessage {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &env) == nil && len(env.Data) > 0 {
		return env.Data
	}
	return b
}

func (c *belluClient) run(ctx context.Context, o BelluOptions, key string) (*BelluResult, error) {
	model := map[string]string{"provider_id": o.Provider, "model_id": o.Model}
	if err := c.waitCatalog(ctx, CatalogWait); err != nil {
		return nil, err
	}
	if code, _, err := c.do(ctx, http.MethodPut, "/api/credential/"+o.Provider, map[string]string{"key": key}); err != nil || code >= 300 {
		return nil, fmt.Errorf("store credential: status %d err %v", code, redactErr(err, key))
	}
	code, b, err := c.do(ctx, http.MethodPost, "/api/session", map[string]any{"model": model})
	if err != nil || code >= 300 {
		return nil, fmt.Errorf("create session: status %d err %v", code, redactErr(err, key))
	}
	var sess struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(unwrap(b), &sess); err != nil || sess.ID == "" {
		return nil, errors.New("create session: no id in response")
	}
	prompt := map[string]any{"text": o.Prompt, "model": model}
	if o.Effort != "" {
		prompt["reasoning_effort"] = o.Effort
	}
	code, b, err = c.do(ctx, http.MethodPost, "/api/session/"+sess.ID+"/prompt", prompt)
	if err != nil || code != http.StatusAccepted {
		return nil, fmt.Errorf("prompt rejected: status %d: %s", code, redactKey(tail(string(b), 200), key))
	}
	// The prompt is queued before busy turns true; give it a moment.
	time.Sleep(2 * time.Second)
	deadline := time.Now().Add(o.Timeout)
	for {
		code, b, err = c.do(ctx, http.MethodGet, "/api/session/"+sess.ID, nil)
		if err == nil && code == 200 {
			var st struct {
				Busy bool `json:"busy"`
			}
			if json.Unmarshal(unwrap(b), &st) == nil && !st.Busy {
				break
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout after %s waiting for idle", o.Timeout)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	code, b, err = c.do(ctx, http.MethodGet, "/api/session/"+sess.ID+"/message", nil)
	if err != nil || code != 200 {
		return nil, fmt.Errorf("read messages: status %d err %v", code, redactErr(err, key))
	}
	return &BelluResult{SessionID: sess.ID, Messages: unwrap(b)}, nil
}

func redactErr(err error, key string) string {
	if err == nil {
		return "<nil>"
	}
	return redactKey(err.Error(), key)
}
