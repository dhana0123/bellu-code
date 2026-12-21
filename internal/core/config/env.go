package config

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/migrate"
)

// EnvConfigContent holds a whole inline JSONC document applied after every
// other source.
const EnvConfigContent = "BELLU_CONFIG_CONTENT"

type envKind int

const (
	kindString envKind = iota
	kindInt
	kindBool
	kindDuration
	kindJSON
)

type envVar struct {
	Name string
	Path []string // config key path
	Kind envKind
}

// envVars lists the BELLU_* variables that map to one config key. Variables
// that are not listed (BELLU_GRAPH_* for example) are not config keys and pass
// through Resolved.Getenv unchanged.
var envVars = []envVar{
	{"BELLU_MODEL", []string{"model"}, kindString},
	{"BELLU_SMALL_MODEL", []string{"small_model"}, kindString},
	{"BELLU_DEFAULT_AGENT", []string{"default_agent"}, kindString},
	{"BELLU_UPDATE", []string{"update"}, kindString},
	{"BELLU_PERMISSIONS", []string{"permissions"}, kindJSON},
	{"BELLU_SKILLS", []string{"skills"}, kindJSON},
	{"BELLU_INSTRUCTIONS", []string{"instructions"}, kindJSON},
	{"BELLU_COMPACTION_AUTO", []string{"compaction", "auto"}, kindBool},
	{"BELLU_HOSTNAME", []string{"server", "hostname"}, kindString},
	{"BELLU_PORT", []string{"server", "port"}, kindInt},
	{"BELLU_PASSWORD", []string{"server", "password"}, kindString},
	{"BELLU_CORS", []string{"server", "cors"}, kindString},
	{"BELLU_INFERENCE_URL", []string{"endpoints", "inference"}, kindString},
	{"BELLU_CATALOG_URL", []string{"endpoints", "catalog"}, kindString},
	{"BELLU_UPDATE_URL", []string{"endpoints", "update"}, kindString},
	{"BELLU_INSTALL_URL", []string{"endpoints", "install"}, kindString},
	{"BELLU_RELEASE_URL", []string{"endpoints", "release"}, kindString},
	{"BELLU_CONSOLE_URL", []string{"endpoints", "console"}, kindString},
	{"BELLU_ACCOUNT_URL", []string{"endpoints", "account"}, kindString},
	{"BELLU_STREAM_IDLE_TIMEOUT_S", []string{"runtime", "stream_idle_timeout_s"}, kindInt},
	{"BELLU_MAX_RETRIES", []string{"runtime", "max_retries"}, kindInt},
	{"BELLU_RUNTIME_SUBAGENT_DEPTH", []string{"runtime", "subagent_depth"}, kindInt},
	{"BELLU_PATHS_ALLOWED", []string{"paths", "allowed"}, kindJSON},
	{"BELLU_BELLU_SCAN_PATH", []string{"scanner", "bellu_scan_path"}, kindString},
	{"BELLU_SCAN_JOB_TIMEOUT", []string{"scanner", "job_timeout"}, kindDuration},
	{"BELLU_INTEL_URL", []string{"intel", "url"}, kindString},
	{"BELLU_BSKG_URL", []string{"bskg", "url"}, kindString},
	{"BELLU_BSKG_KEY", []string{"bskg", "api_key"}, kindString},
	{"BELLU_BSKG_TTL_HOURS", []string{"bskg", "ttl_hours"}, kindInt},
	{"BELLU_BSKG_BATCH_SIZE", []string{"bskg", "batch_size"}, kindInt},
	{"BELLU_BSKG_REQUESTS_PER_MINUTE", []string{"bskg", "requests_per_minute"}, kindInt},
	{"BELLU_BSKG_BACKOFF_INITIAL", []string{"bskg", "backoff_initial"}, kindDuration},
	{"BELLU_BSKG_BACKOFF_MAX", []string{"bskg", "backoff_max"}, kindDuration},
}

var warnedEnv sync.Map

// applyLegacyEnv layers the legacy variable names under the Bellu ones for this
// getenv view (see migrate.BuildEnvOverlay). The process environment is not
// changed. Each warning is logged once per process.
func applyLegacyEnv(getenv func(string) string) func(string) string {
	ov := migrate.BuildEnvOverlay(getenv)
	for _, w := range ov.Warnings {
		if _, dup := warnedEnv.LoadOrStore(w, struct{}{}); !dup {
			slog.Warn(w)
		}
	}
	return ov.Wrap(getenv)
}

// EnvNames returns the names of the variables that map to config keys, plus
// BELLU_CONFIG_CONTENT.
func EnvNames() []string {
	names := make([]string, 0, len(envVars)+1)
	for _, v := range envVars {
		names = append(names, v.Name)
	}
	return append(names, EnvConfigContent)
}

// parseEnvValue converts the text of a variable to the JSON value of its key.
func (v envVar) parseValue(raw string) (any, error) {
	switch v.Kind {
	case kindInt:
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%q is not an integer", raw)
		}
		return n, nil
	case kindBool:
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%q is not a boolean (true or false)", raw)
		}
		return b, nil
	case kindDuration:
		s := strings.TrimSpace(raw)
		if _, err := time.ParseDuration(s); err != nil {
			return nil, fmt.Errorf("%q is not a duration such as 30s or 1h", raw)
		}
		return s, nil
	case kindJSON:
		var out any
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("value is not valid JSON: %v", err)
		}
		return out, nil
	}
	return raw, nil
}

// envLayer builds the layer of all BELLU_* key variables that are set and
// non-empty. Each variable is validated against the config schema on its own
// so an error names the variable. All errors are returned.
func envLayer(getenv func(string) string) (Layer, []error) {
	var cfg Config
	var errs []error
	for _, v := range envVars {
		raw := getenv(v.Name)
		if raw == "" {
			continue
		}
		val, err := v.parseValue(raw)
		if err != nil {
			errs = append(errs, &ParseError{Source: v.Name, Path: strings.Join(v.Path, "."), Reason: err.Error()})
			continue
		}
		var doc any = val
		for i := len(v.Path) - 1; i >= 0; i-- {
			doc = map[string]any{v.Path[i]: doc}
		}
		data, _ := json.Marshal(doc)
		one, err := Parse(v.Name, data)
		if err != nil {
			pe := &ParseError{Source: v.Name, Path: strings.Join(v.Path, "."), Reason: err.Error()}
			if p, ok := err.(*ParseError); ok {
				pe.Reason = p.Reason
			}
			errs = append(errs, pe)
			continue
		}
		Merge(&cfg, one.Config)
	}
	return Layer{Source: "environment", Config: cfg}, errs
}

// lookup returns the text of the config key behind variable name, or "" when
// the name is not a mapped variable or the key has no value.
func (r *Resolved) lookup(name string) string {
	for _, v := range envVars {
		if v.Name != name {
			continue
		}
		data, err := json.Marshal(r.Config)
		if err != nil {
			return ""
		}
		var doc any
		_ = json.Unmarshal(data, &doc)
		for _, k := range v.Path {
			m, ok := doc.(map[string]any)
			if !ok {
				return ""
			}
			doc = m[k]
		}
		switch x := doc.(type) {
		case nil:
			return ""
		case string:
			return x
		case float64:
			return strconv.FormatInt(int64(x), 10)
		case bool:
			return strconv.FormatBool(x)
		default:
			b, _ := json.Marshal(x)
			return string(b)
		}
	}
	return ""
}
