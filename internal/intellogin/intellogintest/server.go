// Package intellogintest provides an in-process fake Bellu Intel OAuth server
// that mirrors the wire protocol of bellu-intel/internal/oauth. It must not
// import internal/intellogin: that package's tests depend on this one.
package intellogintest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ClientID is the only client the fake accepts.
	ClientID = "bellu-code"
	// LoopbackPath is the only loopback redirect path the fake accepts.
	LoopbackPath = "/api/intel/callback"
	// AccessTTLSeconds is the expires_in of issued access tokens.
	AccessTTLSeconds = 900
	// DeviceInterval is the device poll interval in seconds.
	DeviceInterval = 5
)

// Default account and key returned by first-issue responses.
const (
	DefaultEmail = "dev@example.com"
	DefaultName  = "Dev User"
	DefaultKey   = "bskg_fake_key_1234"
)

// DeviceState is the state of the single active device code.
type DeviceState int

const (
	DevicePending DeviceState = iota
	DeviceApproved
	DeviceDenied
	DeviceExpired
)

// Request records one request received by the fake.
type Request struct {
	Method string
	Path   string
	Form   url.Values // query for GET, body for POST
}

type grant struct {
	revoked bool
	issued  bool // first-issue extras already delivered
}

type codeInfo struct {
	challenge, redirect string
	grant               string
	used                bool
}

type device struct {
	state   DeviceState
	grant   string
	redeem  bool
	slowFor int
}

// Server is the fake Intel server.
type Server struct {
	*httptest.Server

	mu      sync.Mutex
	seq     int
	delay   time.Duration
	denyAz  bool
	failTok int // status; 0 = off
	failRev int
	failDev int
	refInv  bool

	email, name, key string

	codes    map[string]*codeInfo
	grants   map[string]*grant
	access   map[string]string // token -> grant
	refresh  map[string]string // token -> grant
	usedRef  map[string]string
	devices  map[string]*device
	revoked  []string
	requests []Request
	lastDev  string
	slowNext int
}

// New starts a fake server. Call Close when done.
func New() *Server {
	s := &Server{
		email: DefaultEmail, name: DefaultName, key: DefaultKey,
		codes: map[string]*codeInfo{}, grants: map[string]*grant{},
		access: map[string]string{}, refresh: map[string]string{},
		usedRef: map[string]string{}, devices: map[string]*device{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", s.handleAuthorize)
	mux.HandleFunc("POST /oauth/token", s.handleToken)
	mux.HandleFunc("POST /oauth/device", s.handleDevice)
	mux.HandleFunc("POST /oauth/revoke", s.handleRevoke)
	s.Server = httptest.NewServer(s.record(mux))
	return s
}

// ---- controls ----

// SetDelay delays every response by d.
func (s *Server) SetDelay(d time.Duration) { s.lock(func() { s.delay = d }) }

// DenyAuthorize makes /oauth/authorize redirect with error=access_denied.
func (s *Server) DenyAuthorize(on bool) { s.lock(func() { s.denyAz = on }) }

// FailToken makes /oauth/token answer with the HTTP status (e.g. 500) and
// {"error":"server_error"}. Zero turns it off.
func (s *Server) FailToken(status int) { s.lock(func() { s.failTok = status }) }

// FailRevoke makes /oauth/revoke answer with the HTTP status. Zero turns it off.
func (s *Server) FailRevoke(status int) { s.lock(func() { s.failRev = status }) }

// FailDevice makes /oauth/device answer with the HTTP status. Zero turns it off.
func (s *Server) FailDevice(status int) { s.lock(func() { s.failDev = status }) }

// InvalidateRefresh makes every refresh_token grant answer invalid_grant, as
// after the grant was revoked on the server. Pass false to restore.
func (s *Server) InvalidateRefresh(on bool) { s.lock(func() { s.refInv = on }) }

// SetAccount sets the email and name of first-issue responses.
func (s *Server) SetAccount(email, name string) { s.lock(func() { s.email, s.name = email, name }) }

// SetKey sets the bskg_api_key of first-issue responses.
func (s *Server) SetKey(key string) { s.lock(func() { s.key = key }) }

// ApproveDevice marks the latest device code approved.
func (s *Server) ApproveDevice() { s.setDevice(DeviceApproved) }

// DenyDevice marks the latest device code denied.
func (s *Server) DenyDevice() { s.setDevice(DeviceDenied) }

// ExpireDevice marks the latest device code expired.
func (s *Server) ExpireDevice() { s.setDevice(DeviceExpired) }

// SlowDownNext makes the next n device polls answer slow_down.
func (s *Server) SlowDownNext(n int) { s.lock(func() { s.slowNext = n }) }

// Revoked returns the tokens received by /oauth/revoke, in order.
func (s *Server) Revoked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.revoked...)
}

// Requests returns every request received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Count returns the number of requests received for path.
func (s *Server) Count(path string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Path == path {
			n++
		}
	}
	return n
}

// RevokeGrants revokes every grant (tokens stop working, refresh gives invalid_grant).
func (s *Server) RevokeGrants() {
	s.lock(func() {
		for _, g := range s.grants {
			g.revoked = true
		}
	})
}

// ---- helpers ----

func (s *Server) lock(f func()) { s.mu.Lock(); f(); s.mu.Unlock() }

func (s *Server) setDevice(st DeviceState) {
	s.lock(func() {
		if d := s.devices[s.lastDev]; d != nil {
			d.state = st
		}
	})
}

func (s *Server) rnd(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s.seq++
	return prefix + hex.EncodeToString(b) + strconv.Itoa(s.seq)
}

func (s *Server) record(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f := r.PostForm
		if r.Method == http.MethodGet {
			f = r.URL.Query()
		}
		s.mu.Lock()
		s.requests = append(s.requests, Request{r.Method, r.URL.Path, f})
		d := s.delay
		s.mu.Unlock()
		if d > 0 {
			select {
			case <-time.After(d):
			case <-r.Context().Done():
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func tokenError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func invalidGrant(w http.ResponseWriter) { tokenError(w, http.StatusBadRequest, "invalid_grant") }

// validLoopback mirrors oauth.MatchRedirect for the bellu-code client.
func validLoopback(s string) bool {
	if s == "" || strings.ContainsAny(s, "?#@\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" || u.Path != LoopbackPath {
		return false
	}
	if h := u.Hostname(); h != "127.0.0.1" && h != "::1" {
		return false
	}
	p, err := strconv.Atoi(u.Port())
	return err == nil && p >= 1 && p <= 65535
}

func verifyS256(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:]) == challenge
}

func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", c)) {
			return false
		}
	}
	return true
}

func validChallenge(c string) bool {
	b, err := base64.RawURLEncoding.DecodeString(c)
	return err == nil && len(b) == 32
}

// ---- handlers ----

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != ClientID {
		http.Error(w, "invalid client_id", http.StatusBadRequest)
		return
	}
	redirect := q.Get("redirect_uri")
	if !validLoopback(redirect) {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	state := q.Get("state")
	back := func(v url.Values) {
		if state != "" {
			v.Set("state", state)
		}
		http.Redirect(w, r, redirect+"?"+v.Encode(), http.StatusFound)
	}
	if q.Get("response_type") != "code" {
		back(url.Values{"error": {"unsupported_response_type"}})
		return
	}
	if q.Get("code_challenge_method") != "S256" || !validChallenge(q.Get("code_challenge")) {
		back(url.Values{"error": {"invalid_request"}})
		return
	}
	s.mu.Lock()
	deny := s.denyAz
	var code string
	if !deny {
		code = s.rnd("code_")
		s.codes[code] = &codeInfo{challenge: q.Get("code_challenge"), redirect: redirect}
	}
	s.mu.Unlock()
	if deny {
		back(url.Values{"error": {"access_denied"}})
		return
	}
	back(url.Values{"code": {code}})
}

func (s *Server) handleToken(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failTok != 0 {
		tokenError(w, s.failTok, "server_error")
		return
	}
	f := r.PostForm
	gt := f.Get("grant_type")
	if gt == "" || f.Get("client_id") == "" {
		tokenError(w, 400, "invalid_request")
		return
	}
	if f.Get("client_id") != ClientID {
		tokenError(w, 401, "invalid_client")
		return
	}
	switch gt {
	case "authorization_code":
		s.tokenCode(w, f)
	case "refresh_token":
		s.tokenRefresh(w, f)
	case "urn:ietf:params:oauth:grant-type:device_code":
		s.tokenDevice(w, f)
	default:
		tokenError(w, 400, "unsupported_grant_type")
	}
}

func (s *Server) newGrant() string {
	id := s.rnd("grant_")
	s.grants[id] = &grant{}
	return id
}

func (s *Server) mint(grantID string) map[string]any {
	at, rt := s.rnd("bat_"), s.rnd("brt_")
	s.access[at] = grantID
	s.refresh[rt] = grantID
	return map[string]any{
		"access_token": at, "refresh_token": rt,
		"token_type": "Bearer", "expires_in": AccessTTLSeconds,
	}
}

func (s *Server) firstIssue(grantID string) map[string]any {
	resp := s.mint(grantID)
	resp["account"] = map[string]string{"email": s.email, "name": s.name}
	s.grants[grantID].issued = true
	return resp
}

func (s *Server) tokenCode(w http.ResponseWriter, f url.Values) {
	code, verifier, redirect := f.Get("code"), f.Get("code_verifier"), f.Get("redirect_uri")
	if code == "" || redirect == "" || !validVerifier(verifier) {
		invalidGrant(w)
		return
	}
	ci := s.codes[code]
	if ci == nil {
		invalidGrant(w)
		return
	}
	if ci.used {
		if g := s.grants[ci.grant]; g != nil {
			g.revoked = true
		}
		invalidGrant(w)
		return
	}
	ci.used = true
	if ci.redirect != redirect || !verifyS256(verifier, ci.challenge) {
		invalidGrant(w)
		return
	}
	ci.grant = s.newGrant()
	writeJSON(w, 200, s.firstIssue(ci.grant))
}

func (s *Server) tokenRefresh(w http.ResponseWriter, f url.Values) {
	rt := f.Get("refresh_token")
	if rt == "" {
		tokenError(w, 400, "invalid_request")
		return
	}
	if s.refInv {
		invalidGrant(w)
		return
	}
	if gid, ok := s.usedRef[rt]; ok {
		if g := s.grants[gid]; g != nil {
			g.revoked = true
		}
		invalidGrant(w)
		return
	}
	gid, ok := s.refresh[rt]
	if !ok || s.grants[gid].revoked {
		invalidGrant(w)
		return
	}
	delete(s.refresh, rt)
	s.usedRef[rt] = gid
	writeJSON(w, 200, s.mint(gid))
}

func (s *Server) tokenDevice(w http.ResponseWriter, f url.Values) {
	dc := f.Get("device_code")
	d := s.devices[dc]
	if dc == "" || d == nil {
		invalidGrant(w)
		return
	}
	if s.slowNext > 0 {
		s.slowNext--
		tokenError(w, 400, "slow_down")
		return
	}
	switch d.state {
	case DevicePending:
		tokenError(w, 400, "authorization_pending")
	case DeviceDenied:
		tokenError(w, 400, "access_denied")
	case DeviceExpired:
		tokenError(w, 400, "expired_token")
	default:
		if d.redeem {
			invalidGrant(w)
			return
		}
		d.redeem = true
		d.grant = s.newGrant()
		writeJSON(w, 200, s.firstIssue(d.grant))
	}
}

func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDev != 0 {
		tokenError(w, s.failDev, "server_error")
		return
	}
	cid := r.PostForm.Get("client_id")
	if cid == "" || cid != ClientID {
		tokenError(w, 400, "invalid_client")
		return
	}
	dc := s.rnd("dc_")
	s.devices[dc] = &device{}
	s.lastDev = dc
	uri := s.URL + "/device"
	writeJSON(w, 200, map[string]any{
		"device_code":               dc,
		"user_code":                 "ABCD-EFGH",
		"verification_uri":          uri,
		"verification_uri_complete": uri + "?code=ABCD-EFGH",
		"expires_in":                600,
		"interval":                  DeviceInterval,
	})
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failRev != 0 {
		tokenError(w, s.failRev, "server_error")
		return
	}
	tok := r.PostForm.Get("token")
	if tok == "" {
		tokenError(w, 400, "invalid_request")
		return
	}
	s.revoked = append(s.revoked, tok)
	gid, ok := s.access[tok]
	if !ok {
		gid, ok = s.refresh[tok]
	}
	if ok {
		s.grants[gid].revoked = true
	}
	w.WriteHeader(http.StatusOK)
}
