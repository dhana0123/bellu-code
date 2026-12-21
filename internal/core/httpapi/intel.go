package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/intellogin"
)

// IntelLogin is the Bellu Intel sign-in service behind /api/intel/*. The
// concrete type is *intellogin.Service; tests supply a fake.
type IntelLogin interface {
	Start(redirectBase string) (string, error)
	Callback(ctx context.Context, state, code string) error
	DeviceStart(ctx context.Context) (intellogin.DeviceStart, error)
	DevicePoll(ctx context.Context) (intellogin.DevicePoll, error)
	Status(ctx context.Context) (intellogin.Status, error)
	Disconnect(ctx context.Context) (upstreamRevoked bool, err error)
}

// Error codes of the intel operations.
const (
	// CodeCallbackUnreachable (409): the server is not on a loopback address,
	// so the popup flow cannot work; the client uses the device flow.
	CodeCallbackUnreachable = "callback_unreachable"
	// CodeIntelUnreachable (502): Intel did not answer, or answered an error.
	CodeIntelUnreachable = "intel_unreachable"
)

// IntelConnectStart is the answer of POST /api/intel/connect/start.
type IntelConnectStart struct {
	URL string `json:"url" jsonschema:"Authorization URL to open in a popup or browser"`
}

// IntelCallbackQuery is the query of GET /api/intel/callback.
type IntelCallbackQuery struct {
	State string `json:"state" jsonschema:"State value issued by intel.connect.start"`
	Code  string `json:"code" jsonschema:"Authorization code from Bellu Intel"`
}

// IntelDisconnect is the answer of DELETE /api/intel/connection.
type IntelDisconnect struct {
	UpstreamRevoked bool `json:"upstreamRevoked" jsonschema:"Whether Bellu Intel confirmed the revocation"`
}

// The callback page. Its texts are fixed: they carry no state, code, account
// or cause.
const (
	intelPageDone   = "Connected to Bellu Intel. You can close this window."
	intelPageFailed = "Sign-in failed. Close this window and try again."
)

// The redirect base is Deps.IntelRedirectBase: the server's bound loopback
// address, set by the serve command once the listener is bound.
func init() {
	declare(
		contract.Op{ID: "intel.connect.start", Method: "POST", Path: "/api/intel/connect/start",
			Response: map[int]any{200: IntelConnectStart{}}, Errors: []int{409, 502, 503}},
		// Public: the browser follows the redirect from Intel without the API
		// token. Single-use state is the only credential.
		contract.Op{ID: "intel.callback", Method: "GET", Path: "/api/intel/callback", Public: true,
			Query:    IntelCallbackQuery{},
			Response: map[int]any{200: nil}, Errors: []int{400}},
		contract.Op{ID: "intel.device.start", Method: "POST", Path: "/api/intel/device/start",
			Response: map[int]any{200: intellogin.DeviceStart{}}, Errors: []int{502, 503}},
		contract.Op{ID: "intel.device.poll", Method: "POST", Path: "/api/intel/device/poll",
			Response: map[int]any{200: intellogin.DevicePoll{}}, Errors: []int{502, 503}},
		contract.Op{ID: "intel.status", Method: "GET", Path: "/api/intel/status",
			Response: map[int]any{200: intellogin.Status{}}, Errors: []int{503}},
		contract.Op{ID: "intel.disconnect", Method: "DELETE", Path: "/api/intel/connection",
			Response: map[int]any{200: IntelDisconnect{}}, Errors: []int{503}},
	)
}

func errIntelUnavailable() error {
	return &codedError{code: CodeUnavailable, message: "bellu intel sign-in is not available"}
}

// errIntelUpstream hides the cause: only the fixed message leaves the server.
func errIntelUpstream() error {
	return &codedError{code: CodeIntelUnreachable, message: "bellu intel did not answer"}
}

func (c *Core) intelStart(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		return errIntelUnavailable()
	}
	u, err := c.d.IntelLogin.Start(c.d.IntelRedirectBase)
	switch {
	case errors.Is(err, intellogin.ErrCallbackUnreachable):
		return &codedError{code: CodeCallbackUnreachable, message: "the server is not on a loopback address; use the device flow"}
	case err != nil:
		return errIntelUpstream()
	}
	return ok(w, http.StatusOK, IntelConnectStart{URL: u})
}

// intelCallback never logs or echoes the state, the code or the cause.
func (c *Core) intelCallback(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		intelPage(w, http.StatusBadRequest, false)
		return nil
	}
	q := r.URL.Query()
	if err := c.d.IntelLogin.Callback(r.Context(), q.Get("state"), q.Get("code")); err != nil {
		intelPage(w, http.StatusBadRequest, false)
		return nil
	}
	intelPage(w, http.StatusOK, true)
	return nil
}

// intelPage writes the callback page. The success page carries one inline
// script under a per-request nonce; it only posts a fixed hint to the opener
// and closes. The failure page has no script.
func intelPage(w http.ResponseWriter, status int, done bool) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	if !done {
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'none'")
		w.WriteHeader(status)
		_, _ = w.Write([]byte("<!doctype html><meta charset=\"utf-8\"><title>Bellu Intel</title><p>" + intelPageFailed + "</p>\n"))
		return
	}
	nonce := newNonce()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'")
	w.WriteHeader(status)
	_, _ = w.Write([]byte("<!doctype html><meta charset=\"utf-8\"><title>Bellu Intel</title><p>" + intelPageDone + "</p>\n" +
		"<script nonce=\"" + nonce + "\">try{if(window.opener){window.opener.postMessage({type:\"bellu-intel-connected\"},location.origin)}}catch(e){}window.close()</script>\n"))
}

func newNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (c *Core) intelDeviceStart(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		return errIntelUnavailable()
	}
	d, err := c.d.IntelLogin.DeviceStart(r.Context())
	if err != nil {
		return errIntelUpstream()
	}
	return ok(w, http.StatusOK, d)
}

func (c *Core) intelDevicePoll(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		return errIntelUnavailable()
	}
	p, err := c.d.IntelLogin.DevicePoll(r.Context())
	if err != nil {
		return errIntelUpstream()
	}
	return ok(w, http.StatusOK, p)
}

func (c *Core) intelStatus(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		return errIntelUnavailable()
	}
	s, err := c.d.IntelLogin.Status(r.Context())
	if err != nil {
		return errIntelUnavailable()
	}
	return ok(w, http.StatusOK, s)
}

func (c *Core) intelDisconnect(w http.ResponseWriter, r *http.Request) error {
	if c.d.IntelLogin == nil {
		return errIntelUnavailable()
	}
	revoked, err := c.d.IntelLogin.Disconnect(r.Context())
	if err != nil {
		return errIntelUnavailable()
	}
	return ok(w, http.StatusOK, IntelDisconnect{UpstreamRevoked: revoked})
}
