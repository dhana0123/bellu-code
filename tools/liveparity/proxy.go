package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Exchange is one recorded request and response (design: Data Models).
type Exchange struct {
	Side     string // "oracle" or "bellu"
	Method   string
	Path     string
	Headers  map[string]string // redacted
	Body     json.RawMessage   // redacted
	Status   int
	Response []byte // raw stream, redacted
}

const redacted = "[REDACTED]"

// minSecretLen keeps very short environment values from redacting ordinary text.
const minSecretLen = 8

var credentialHeaders = map[string]bool{
	"authorization":  true,
	"x-api-key":      true,
	"x-goog-api-key": true,
	"api-key":        true,
}

// Proxy is a recording reverse proxy. Requests to /<side>/<rest> are forwarded
// to Target + /<rest> and recorded in the slot of that side.
type Proxy struct {
	Target  *url.URL
	Client  *http.Client
	secrets []string
	forms   []string // raw and JSON-escaped forms of secrets

	mu    sync.Mutex
	slots map[string][]Exchange
	srv   *http.Server
	ln    net.Listener
}

// NewProxy builds a proxy toward target. Every value in secrets (and every
// value of an environment variable named in secretEnv) is redacted.
func NewProxy(target string, secrets []string) (*Proxy, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	p := &Proxy{
		Target: u,
		// No overall timeout: model streams are long.
		Client: &http.Client{Transport: http.DefaultTransport},
		slots:  map[string][]Exchange{},
	}
	for _, s := range secrets {
		if len(s) >= minSecretLen {
			p.secrets = append(p.secrets, s)
		}
	}
	p.forms = secretForms(p.secrets)
	return p, nil
}

// EnvSecrets returns the non-empty values of the named environment variables.
func EnvSecrets(names ...string) []string {
	var out []string
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Start listens on a free loopback port.
func (p *Proxy) Start() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	p.ln = ln
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	return nil
}

// Close stops the proxy.
func (p *Proxy) Close() {
	if p.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = p.srv.Shutdown(ctx)
		_ = p.srv.Close()
	}
}

// BaseURL is the URL a client of the given side uses in place of the provider's
// base URL (for example http://127.0.0.1:PORT/bellu).
func (p *Proxy) BaseURL(side string) string {
	return "http://" + p.ln.Addr().String() + "/" + side
}

// Exchanges returns a copy of the recorded exchanges of side, in request order.
func (p *Proxy) Exchanges(side string) []Exchange {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Exchange(nil), p.slots[side]...)
}

// Redact replaces every secret value in s.
func (p *Proxy) Redact(s string) string {
	return redactForms(s, p.forms)
}

// secretForms returns each secret plus its JSON-escaped forms (with and
// without HTML escaping, no surrounding quotes), deduplicated.
func secretForms(secrets []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(f string) {
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, s := range secrets {
		add(s)
		if b, err := json.Marshal(s); err == nil && len(b) >= 2 {
			add(string(b[1 : len(b)-1]))
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if enc.Encode(s) == nil {
			b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
			if len(b) >= 2 {
				add(string(b[1 : len(b)-1]))
			}
		}
	}
	return out
}

// redactForms replaces every form in s.
func redactForms(s string, forms []string) string {
	for _, f := range forms {
		s = strings.ReplaceAll(s, f, redacted)
	}
	return s
}

func (p *Proxy) redactHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		lk := strings.ToLower(k)
		if credentialHeaders[lk] {
			out[lk] = redacted
			continue
		}
		out[lk] = p.Redact(strings.Join(v, ", "))
	}
	return out
}

func (p *Proxy) redactBody(b []byte) json.RawMessage {
	s := p.Redact(string(b))
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	q, _ := json.Marshal(s)
	return q
}

// redactQuery masks credential-like and secret query values.
func (p *Proxy) redactQuery(q url.Values) string {
	for k := range q {
		lk := strings.ToLower(k)
		if lk == "key" || lk == "api_key" || lk == "api-key" || lk == "x-goog-api-key" {
			q[k] = []string{redacted}
			continue
		}
		for i, v := range q[k] {
			q[k][i] = p.Redact(v)
		}
	}
	return q.Encode()
}

var hopHeaders = []string{"Connection", "Keep-Alive", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Accept-Encoding"}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	trim := strings.TrimPrefix(r.URL.Path, "/")
	side, rest, _ := strings.Cut(trim, "/")
	if side == "" {
		http.Error(w, "missing side prefix", http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	up := *p.Target
	up.Path = strings.TrimRight(p.Target.Path, "/") + "/" + rest
	up.RawQuery = r.URL.RawQuery
	req, err := http.NewRequestWithContext(r.Context(), r.Method, up.String(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, "bad upstream request", http.StatusBadGateway)
		return
	}
	req.Header = r.Header.Clone()
	for _, h := range hopHeaders {
		req.Header.Del(h)
	}
	ex := Exchange{
		Side:    side,
		Method:  r.Method,
		Path:    "/" + rest,
		Headers: p.redactHeaders(r.Header),
		Body:    p.redactBody(body),
	}
	if q := r.URL.Query(); len(q) > 0 {
		ex.Path += "?" + p.redactQuery(q)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		ex.Status = http.StatusBadGateway
		ex.Response = []byte(p.Redact(err.Error()))
		p.record(side, ex)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.Header().Del("Content-Length")
	w.WriteHeader(resp.StatusCode)
	ex.Status = resp.StatusCode
	var rec bytes.Buffer
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			rec.Write(buf[:n])
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			break
		}
	}
	ex.Response = []byte(p.Redact(rec.String()))
	p.record(side, ex)
}

func (p *Proxy) record(side string, ex Exchange) {
	p.mu.Lock()
	p.slots[side] = append(p.slots[side], ex)
	p.mu.Unlock()
}
