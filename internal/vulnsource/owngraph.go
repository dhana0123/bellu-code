package vulnsource

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/config"
)

// Own_Graph storage names (design: "Own_Graph storage").
const (
	OwnGraphKeyEntry  = "vuln/own_graph_key"
	OwnGraphURLConfig = "vuln.graph_url"
)

// Failure codes of an Own_Graph test or save (Requirement 9.2, 9.8).
const (
	CodeURLInvalid           = "url_invalid"
	CodeUnreachable          = "unreachable"
	CodeTimeout              = "timeout"
	CodeKeyRejected          = "key_rejected"
	CodeIncompatibleResponse = "incompatible_response"
	CodeStorageFailed        = "storage_failed"
)

// OwnGraphTestTimeout bounds one connection test.
const OwnGraphTestTimeout = 10 * time.Second

// ErrStorage means a credential or config write failed and the previous pair
// was kept. Its code is storage_failed.
var ErrStorage = errors.New("storage_failed")

// OwnGraphError is returned by Save when the test fails or storage fails.
// It never contains the key.
type OwnGraphError struct{ Code string }

func (e *OwnGraphError) Error() string { return "own graph: " + e.Code }

// Is makes errors.Is(err, ErrStorage) true for storage_failed.
func (e *OwnGraphError) Is(target error) bool {
	return target == ErrStorage && e.Code == CodeStorageFailed
}

// ErrorCode returns the failure code carried by err, or "".
func ErrorCode(err error) string {
	var e *OwnGraphError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// KeyStore holds the Own_Graph API key (credential store entry vuln/own_graph_key).
type KeyStore interface {
	Get(ctx context.Context) (key config.Secret, ok bool, err error)
	Put(ctx context.Context, key config.Secret) error
	Delete(ctx context.Context) error
}

// URLStore holds the Own_Graph URL (config key vuln.graph_url).
type URLStore interface {
	Get(ctx context.Context) (url string, ok bool, err error)
	Set(ctx context.Context, url string) error
	Clear(ctx context.Context) error
}

// TestResult is the outcome of a connection test. Code is empty when OK.
type TestResult struct {
	OK   bool   `json:"ok"`
	Code string `json:"code,omitempty"`
}

// State is the stored Own_Graph configuration. It has no key field.
type State struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
}

// Checker func type used to replace the network check in tests.
type OwnGraphCheckFunc func(ctx context.Context, url string, key config.Secret) TestResult

// OwnGraph tests, saves and removes the user's own Bellu Graph.
type OwnGraph struct {
	keys  KeyStore
	urls  URLStore
	check OwnGraphCheckFunc
	mu    sync.Mutex // serializes Save and Remove
}

// NewOwnGraph returns the service. A nil check uses the real BSKG check.
func NewOwnGraph(keys KeyStore, urls URLStore, check OwnGraphCheckFunc) *OwnGraph {
	if check == nil {
		check = CheckOwnGraph
	}
	return &OwnGraph{keys: keys, urls: urls, check: check}
}

// Test validates the URL and key against the graph and stores nothing.
func (g *OwnGraph) Test(ctx context.Context, url, key string) TestResult {
	return g.check(ctx, url, config.Secret(key))
}

// Save re-runs the check, then writes key and URL all-or-nothing.
func (g *OwnGraph) Save(ctx context.Context, url, key string) (State, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r := g.check(ctx, url, config.Secret(key)); !r.OK {
		return g.State(ctx), &OwnGraphError{Code: r.Code}
	}
	oldKey, hadKey, err := g.keys.Get(ctx)
	if err != nil {
		return g.State(ctx), storageErr()
	}
	if err := g.keys.Put(ctx, config.Secret(key)); err != nil {
		return g.State(ctx), storageErr()
	}
	if err := g.urls.Set(ctx, url); err != nil {
		g.restoreKey(ctx, oldKey, hadKey)
		return g.State(ctx), storageErr()
	}
	return State{Configured: true, URL: url}, nil
}

// Remove deletes key and URL all-or-nothing.
func (g *OwnGraph) Remove(ctx context.Context) (State, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	oldKey, hadKey, err := g.keys.Get(ctx)
	if err != nil {
		return g.State(ctx), storageErr()
	}
	if err := g.keys.Delete(ctx); err != nil {
		return g.State(ctx), storageErr()
	}
	if err := g.urls.Clear(ctx); err != nil {
		g.restoreKey(ctx, oldKey, hadKey)
		return g.State(ctx), storageErr()
	}
	return State{}, nil
}

// State reports whether both a URL and a key are stored. It never returns the key.
func (g *OwnGraph) State(ctx context.Context) State {
	u, uok, err := g.urls.Get(ctx)
	if err != nil || !uok || u == "" {
		return State{}
	}
	k, kok, err := g.keys.Get(ctx)
	if err != nil || !kok || k.Reveal() == "" {
		return State{}
	}
	return State{Configured: true, URL: u}
}

func (g *OwnGraph) restoreKey(ctx context.Context, old config.Secret, had bool) {
	if had {
		_ = g.keys.Put(ctx, old)
	} else {
		_ = g.keys.Delete(ctx)
	}
}

func storageErr() error { return &OwnGraphError{Code: CodeStorageFailed} }

// statusTransport records the last HTTP status the graph returned.
type statusTransport struct {
	base   http.RoundTripper
	mu     sync.Mutex
	status int
}

func (t *statusTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err == nil {
		t.mu.Lock()
		t.status = resp.StatusCode
		t.mu.Unlock()
	}
	return resp, err
}

// CheckOwnGraph validates the URL, then searches the graph under a 10 s
// context and maps the outcome to exactly one failure code.
func CheckOwnGraph(ctx context.Context, url string, key config.Secret) TestResult {
	return checkOwnGraph(ctx, url, key, nil)
}

func checkOwnGraph(ctx context.Context, url string, key config.Secret, base http.RoundTripper) TestResult {
	url = strings.TrimSpace(url)
	if err := config.ValidateGraphURL(OwnGraphURLConfig, url); err != nil {
		return TestResult{Code: CodeURLInvalid}
	}
	if strings.TrimSpace(key.Reveal()) == "" {
		return TestResult{Code: CodeKeyRejected}
	}
	if base == nil {
		base = http.DefaultTransport
	}
	st := &statusTransport{base: base}
	ctx, cancel := context.WithTimeout(ctx, OwnGraphTestTimeout)
	defer cancel()
	c := bskg.New(bskg.Config{URL: url, Key: key.Reveal(), Timeout: OwnGraphTestTimeout, HTTP: &http.Client{Transport: st}})
	res, err := c.Search(ctx, "CVE", 1, "")
	if err == nil {
		var list struct {
			Items *[]json.RawMessage `json:"items"`
		}
		if json.Unmarshal(res.Body, &list) != nil || list.Items == nil {
			return TestResult{Code: CodeIncompatibleResponse}
		}
		return TestResult{OK: true}
	}
	var verr *bskg.ValidationError
	switch {
	case errors.As(err, &verr):
		return TestResult{Code: CodeURLInvalid}
	case errors.Is(err, bskg.ErrNotFound):
		return TestResult{Code: CodeIncompatibleResponse}
	}
	switch bskg.Cause(err) {
	case bskg.CauseTimeout:
		return TestResult{Code: CodeTimeout}
	case bskg.CauseUnauthorized:
		return TestResult{Code: CodeKeyRejected}
	case bskg.CauseUnreachable:
		// A 2xx whose body is not the BSKG envelope is reported by the client
		// as unreachable; the recorded status tells the two apart.
		st.mu.Lock()
		s := st.status
		st.mu.Unlock()
		if s >= 200 && s <= 299 {
			return TestResult{Code: CodeIncompatibleResponse}
		}
		return TestResult{Code: CodeUnreachable}
	default: // rate_limited, not_configured, anything else
		return TestResult{Code: CodeUnreachable}
	}
}
