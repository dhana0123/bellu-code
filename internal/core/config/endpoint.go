package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
)

// Status tells how a Service_Endpoint resolved.
type Status int

const (
	// StatusOK means the URL is usable.
	StatusOK Status = iota
	// StatusUnset means no source supplied a value.
	StatusUnset
	// StatusInvalid means the winning value is not an absolute http or https
	// URL. No lower-precedence value is used in its place.
	StatusInvalid
)

func (s Status) String() string {
	switch s {
	case StatusOK:
		return "ok"
	case StatusUnset:
		return "unset"
	case StatusInvalid:
		return "invalid"
	}
	return "unknown"
}

// Endpoint names accepted by Endpoint.
const (
	EndpointInference = "inference"
	EndpointCatalog   = "catalog"
	EndpointUpdate    = "update"
	EndpointInstall   = "install"
	EndpointRelease   = "release"
	EndpointConsole   = "console"
	EndpointAccount   = "account"
	EndpointBSKG      = "bskg"
)

// endpointSetting describes where an endpoint lives in Bellu_Config.
type endpointSetting struct {
	Key string // config key path
	Env string // environment variable
}

var endpointSettings = map[string]endpointSetting{
	EndpointInference: {"endpoints.inference", "BELLU_INFERENCE_URL"},
	EndpointCatalog:   {"endpoints.catalog", "BELLU_CATALOG_URL"},
	EndpointUpdate:    {"endpoints.update", "BELLU_UPDATE_URL"},
	EndpointInstall:   {"endpoints.install", "BELLU_INSTALL_URL"},
	EndpointRelease:   {"endpoints.release", "BELLU_RELEASE_URL"},
	EndpointConsole:   {"endpoints.console", "BELLU_CONSOLE_URL"},
	EndpointAccount:   {"endpoints.account", "BELLU_ACCOUNT_URL"},
	EndpointBSKG:      {"bskg.url", "BELLU_BSKG_URL"},
}

// EndpointNames lists the endpoint names Endpoint understands.
func EndpointNames() []string {
	return []string{
		EndpointInference, EndpointCatalog, EndpointUpdate, EndpointInstall,
		EndpointRelease, EndpointConsole, EndpointAccount, EndpointBSKG,
	}
}

// EndpointSetting returns the config key and environment variable that hold
// the named endpoint, for messages that name the setting.
func EndpointSetting(name string) (key, env string, ok bool) {
	s, ok := endpointSettings[name]
	return s.Key, s.Env, ok
}

// ValidEndpointURL reports whether raw is an absolute http or https URL with a
// host.
func ValidEndpointURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Hostname() == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// EndpointFrom resolves one endpoint from merged config c. The merge in Load
// already applies env over files over build defaults, so the value in c is the
// highest-precedence one. A non-empty value that is not an absolute http(s)
// URL yields ("", StatusInvalid); nothing falls back. A blank value is unset.
func EndpointFrom(c Config, name string) (string, Status) {
	raw := rawEndpoint(c, name)
	if strings.TrimSpace(raw) == "" {
		return "", StatusUnset
	}
	if !ValidEndpointURL(raw) {
		return "", StatusInvalid
	}
	return strings.TrimSpace(raw), StatusOK
}

func rawEndpoint(c Config, name string) string {
	if name == EndpointBSKG {
		if c.BSKG != nil {
			return c.BSKG.URL
		}
		return ""
	}
	e := c.Endpoints
	if e == nil {
		return ""
	}
	switch name {
	case EndpointInference:
		return e.Inference
	case EndpointCatalog:
		return e.Catalog
	case EndpointUpdate:
		return e.Update
	case EndpointInstall:
		return e.Install
	case EndpointRelease:
		return e.Release
	case EndpointConsole:
		return e.Console
	case EndpointAccount:
		return e.Account
	}
	return ""
}

// Endpoint resolves the named Service_Endpoint. An unknown name is unset.
func (r *Resolved) Endpoint(name string) (string, Status) {
	if _, ok := endpointSettings[name]; !ok {
		return "", StatusUnset
	}
	return EndpointFrom(r.Config, name)
}

// DisabledMessage is the log line for a feature that is off because endpoint
// name is not usable. It names the config key and environment variable.
func DisabledMessage(name, feature string, st Status) string {
	s := endpointSettings[name]
	why := "is not set"
	if st == StatusInvalid {
		why = "is not an absolute http or https URL"
	}
	return fmt.Sprintf("%s disabled: setting %s (env %s) %s", feature, s.Key, s.Env, why)
}

// EndpointLog writes each disabled-feature line once per endpoint and status.
type EndpointLog struct {
	mu   sync.Mutex
	seen map[string]bool
	log  *slog.Logger
}

// NewEndpointLog returns a logger; a nil l uses slog.Default.
func NewEndpointLog(l *slog.Logger) *EndpointLog {
	if l == nil {
		l = slog.Default()
	}
	return &EndpointLog{seen: map[string]bool{}, log: l}
}

// Require resolves name and, when it is not usable, logs one line that names
// the setting (once per endpoint and status). It returns the URL and whether
// the dependent feature may run.
func (e *EndpointLog) Require(r *Resolved, name, feature string) (string, bool) {
	u, st := r.Endpoint(name)
	if st == StatusOK {
		return u, true
	}
	key := fmt.Sprintf("%s/%d", name, st)
	e.mu.Lock()
	first := !e.seen[key]
	e.seen[key] = true
	e.mu.Unlock()
	if first {
		e.log.Warn(DisabledMessage(name, feature, st))
	}
	return "", false
}
