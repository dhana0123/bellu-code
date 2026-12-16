// Package config holds the typed Bellu_Config, its defaults and the source of
// the published JSON schemas (schema/config.schema.json, schema/theme.schema.json).
//
// Struct tags:
//
//	json:"name,omitempty"   JSON key. Every key is optional in a file.
//	jsonschema:"k=v;k=v"    constraints: minimum, maximum, minLength, enum (a|b|c),
//	                        pattern, default, required
//	description:"..."       schema description
//
// The defaults written in `default=` tags must equal Default(); a test checks it.
package config

//go:generate go run ./schemagen -out ../../../schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

const (
	// SchemaURL is the Bellu-owned `$schema` / `$id` of config files.
	SchemaURL = "https://belluai.com/schema/config.json"
	// ThemeSchemaURL is the Bellu-owned `$id` of theme files.
	ThemeSchemaURL = "https://belluai.com/schema/theme.json"
)

// Config is the whole Bellu_Config document. Scalars use their zero value as
// "unset"; booleans and ints whose zero value is meaningful are pointers.
type Config struct {
	Schema       string               `json:"$schema,omitempty" description:"JSON schema reference for configuration validation"`
	Model        string               `json:"model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$" description:"Default model as provider/model, optionally followed by #variant"`
	SmallModel   string               `json:"small_model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$" description:"Model used for small tasks such as titles"`
	DefaultAgent string               `json:"default_agent,omitempty" description:"Default primary agent when no session agent is selected"`
	Agents       map[string]Agent     `json:"agents,omitempty" description:"Built-in agent overrides and custom agent definitions"`
	Permissions  Permissions          `json:"permissions,omitempty" description:"Tool permission rules: tool name (or *) to an action or to an ordered map of glob pattern to action; the last matching pattern wins"`
	Providers    map[string]Provider  `json:"providers,omitempty" description:"Provider configuration by provider id"`
	MCP          map[string]MCPServer `json:"mcp,omitempty" description:"MCP servers by name"`
	Skills       []string             `json:"skills,omitempty" description:"Extra folders to discover skills in"`
	Commands     map[string]Command   `json:"commands,omitempty" description:"Named slash command definitions"`
	Instructions []string             `json:"instructions,omitempty" description:"Extra paths supplying ambient instructions"`
	Compaction   *Compaction          `json:"compaction,omitempty" description:"Conversation compaction behavior"`
	Shell        string               `json:"shell,omitempty" description:"Default shell for the shell tool"`
	Username     string               `json:"username,omitempty" description:"Username shown in conversations"`
	Update       string               `json:"update,omitempty" jsonschema:"enum=disable|notify|auto" description:"Disable updates, notify when one is available, or install automatically"`
	Server       *Server              `json:"server,omitempty" description:"HTTP listener settings"`
	Endpoints    *Endpoints           `json:"endpoints,omitempty" description:"Bellu service endpoints; a feature whose endpoint is unset is disabled"`
	Runtime      *Runtime             `json:"runtime,omitempty" description:"Model request runtime limits"`
	Paths        *Paths               `json:"paths,omitempty" description:"Filesystem access settings for tools"`
	Scanner      *Scanner             `json:"scanner,omitempty" description:"Bellu_Scan settings"`
	BSKG         *BSKG                `json:"bskg,omitempty" description:"Bellu Security Knowledge Graph lookup settings"`
}

// Agent configures a built-in or custom agent.
type Agent struct {
	Model       string          `json:"model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$"`
	Prompt      string          `json:"prompt,omitempty" description:"System prompt of the agent"`
	Description string          `json:"description,omitempty"`
	Mode        string          `json:"mode,omitempty" jsonschema:"enum=subagent|primary|all"`
	Hidden      *bool           `json:"hidden,omitempty"`
	Color       string          `json:"color,omitempty" jsonschema:"pattern=^#[0-9a-fA-F]{6}$"`
	Steps       int             `json:"steps,omitempty" jsonschema:"minimum=1" description:"Maximum agent steps per turn"`
	Disabled    *bool           `json:"disabled,omitempty"`
	Tools       map[string]bool `json:"tools,omitempty" description:"Tool name to enabled flag"`
	Permissions Permissions     `json:"permissions,omitempty" description:"Agent rules; they override the global rules"`
}

// Command is a named slash command.
type Command struct {
	Template    string `json:"template" jsonschema:"required;minLength=1"`
	Description string `json:"description,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Model       string `json:"model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$"`
	Subagent    *bool  `json:"subagent,omitempty"`
}

// Compaction controls conversation compaction.
type Compaction struct {
	Auto          *bool `json:"auto,omitempty" jsonschema:"default=true" description:"Compact automatically when the context window is nearly full"`
	ReserveTokens *int  `json:"reserve_tokens,omitempty" jsonschema:"minimum=0;default=20000" description:"Tokens kept free below the model context window before compaction"`
}

// Provider overrides or declares a model provider.
type Provider struct {
	Name     string                   `json:"name,omitempty"`
	Endpoint string                   `json:"endpoint,omitempty" jsonschema:"pattern=^https?://"`
	Env      []string                 `json:"env,omitempty" description:"Environment variables that may hold the credential"`
	Options  map[string]any           `json:"options,omitempty" description:"Provider specific settings"`
	Headers  map[string]string        `json:"headers,omitempty"`
	Models   map[string]ModelOverride `json:"models,omitempty" description:"Per-model overrides merged over the Model_Catalog entry"`
}

// ModelOverride is applied on top of a catalog entry.
type ModelOverride struct {
	Name         string             `json:"name,omitempty"`
	Disabled     *bool              `json:"disabled,omitempty"`
	Limit        *ModelLimit        `json:"limit,omitempty"`
	Cost         *ModelCost         `json:"cost,omitempty"`
	Capabilities *ModelCapabilities `json:"capabilities,omitempty"`
	Options      map[string]any     `json:"options,omitempty"`
	Headers      map[string]string  `json:"headers,omitempty"`
}

// ModelLimit holds token limits.
type ModelLimit struct {
	Context int `json:"context,omitempty" jsonschema:"minimum=1"`
	Input   int `json:"input,omitempty" jsonschema:"minimum=1"`
	Output  int `json:"output,omitempty" jsonschema:"minimum=1"`
}

// ModelCost holds USD prices per million tokens.
type ModelCost struct {
	Input      *float64 `json:"input,omitempty" jsonschema:"minimum=0"`
	Output     *float64 `json:"output,omitempty" jsonschema:"minimum=0"`
	CacheRead  *float64 `json:"cache_read,omitempty" jsonschema:"minimum=0"`
	CacheWrite *float64 `json:"cache_write,omitempty" jsonschema:"minimum=0"`
}

// ModelCapabilities are partial: unset fields fall back to the catalog.
type ModelCapabilities struct {
	Tools       *bool    `json:"tools,omitempty"`
	Reasoning   *bool    `json:"reasoning,omitempty"`
	Temperature *bool    `json:"temperature,omitempty"`
	Input       []string `json:"input,omitempty" description:"Input modalities, for example text, image"`
	Output      []string `json:"output,omitempty" description:"Output modalities"`
}

// MCPServer declares one MCP server. Local servers need `command`, remote
// servers need `url`.
type MCPServer struct {
	Type    string            `json:"type" jsonschema:"required;enum=local|remote"`
	Command []string          `json:"command,omitempty" jsonschema:"minItems=1" description:"Command and arguments of a local server"`
	Cwd     string            `json:"cwd,omitempty" description:"Working directory of a local server"`
	Env     map[string]string `json:"env,omitempty" description:"Environment of a local server"`
	URL     string            `json:"url,omitempty" jsonschema:"pattern=^https?://" description:"Streamable HTTP URL of a remote server"`
	Headers map[string]string `json:"headers,omitempty" description:"Headers sent to a remote server"`
	Enabled *bool             `json:"enabled,omitempty" jsonschema:"default=true"`
	Timeout int               `json:"timeout,omitempty" jsonschema:"minimum=1;maximum=3600;default=30" description:"Seconds allowed to connect and to run one call"`
}

// JSONSchemaExtend adds the type specific requirements.
func (MCPServer) JSONSchemaExtend(s map[string]any) {
	s["allOf"] = []any{
		map[string]any{
			"if":   map[string]any{"properties": map[string]any{"type": map[string]any{"const": "local"}}},
			"then": map[string]any{"required": []any{"command"}},
		},
		map[string]any{
			"if":   map[string]any{"properties": map[string]any{"type": map[string]any{"const": "remote"}}},
			"then": map[string]any{"required": []any{"url"}},
		},
	}
}

// Server holds the listener settings.
type Server struct {
	Hostname string `json:"hostname,omitempty" jsonschema:"default=127.0.0.1" description:"Listen address; a non-loopback address needs a password"`
	Port     int    `json:"port,omitempty" jsonschema:"minimum=1;maximum=65535;default=4096"`
	Password string `json:"password,omitempty" description:"Basic auth password (user bellu)"`
	CORS     string `json:"cors,omitempty" description:"Allowed CORS origin"`
}

// Endpoints are the Bellu service URLs. Only Release has a built-in default.
type Endpoints struct {
	Inference string `json:"inference,omitempty" jsonschema:"pattern=^https?://" description:"Inference endpoint of the Bellu-hosted provider"`
	Catalog   string `json:"catalog,omitempty" jsonschema:"pattern=^https?://" description:"Model_Catalog source URL"`
	Update    string `json:"update,omitempty" jsonschema:"pattern=^https?://" description:"Update API endpoint"`
	Install   string `json:"install,omitempty" jsonschema:"pattern=^https?://" description:"Install script URL"`
	Release   string `json:"release,omitempty" jsonschema:"pattern=^https?://;default=https://github.com/dhana0123/bellu-code/releases" description:"Release location"`
	Console   string `json:"console,omitempty" jsonschema:"pattern=^https?://" description:"Console link target shown in the app"`
	Account   string `json:"account,omitempty" jsonschema:"pattern=^https?://" description:"Account link target shown in the app"`
}

// Runtime limits model requests.
type Runtime struct {
	StreamIdleTimeoutS int  `json:"stream_idle_timeout_s,omitempty" jsonschema:"minimum=10;maximum=600;default=120" description:"Seconds without a stream part before the request fails"`
	MaxRetries         *int `json:"max_retries,omitempty" jsonschema:"minimum=0;maximum=10;default=3" description:"Retries after the first request for retryable errors"`
}

// Paths widens the filesystem scope of tools.
type Paths struct {
	Allowed []string `json:"allowed,omitempty" description:"Absolute paths outside the project that tools may access"`
}

// Scanner configures Bellu_Scan.
type Scanner struct {
	BelluScanPath string `json:"bellu_scan_path,omitempty" description:"Path of the bellu-scan binary; empty uses the bundled copy"`
	JobTimeout    string `json:"job_timeout,omitempty" jsonschema:"pattern=^([0-9]+(\\.[0-9]+)?(ns|us|ms|s|m|h))+$;default=1h" description:"Duration after which a scan job is cancelled"`
}

// BSKG configures lookups against the Bellu Security Knowledge Graph.
type BSKG struct {
	URL               string `json:"url,omitempty" jsonschema:"pattern=^https?://;default=https://graph.belluai.com"`
	APIKey            string `json:"api_key,omitempty" description:"Bearer key; never printed in logs or API responses"`
	TTLHours          int    `json:"ttl_hours,omitempty" jsonschema:"minimum=1;maximum=720;default=24" description:"Hours before a cached lookup is stale"`
	BatchSize         int    `json:"batch_size,omitempty" jsonschema:"minimum=1;maximum=1000;default=100"`
	RequestsPerMinute int    `json:"requests_per_minute,omitempty" jsonschema:"minimum=1;maximum=600;default=60"`
	BackoffInitial    string `json:"backoff_initial,omitempty" jsonschema:"pattern=^([0-9]+(\\.[0-9]+)?(ns|us|ms|s|m|h))+$;default=1m"`
	BackoffMax        string `json:"backoff_max,omitempty" jsonschema:"pattern=^([0-9]+(\\.[0-9]+)?(ns|us|ms|s|m|h))+$;default=60m"`
}

// Permission actions.
const (
	ActionAllow = "allow"
	ActionAsk   = "ask"
	ActionDeny  = "deny"
)

// Permissions maps a tool name (or "*") to a rule.
type Permissions map[string]PermissionRule

// PatternRule is one glob pattern and its action.
type PatternRule struct {
	Pattern string
	Action  string
}

// PermissionRule is either one action for the whole tool (Action) or an
// ordered list of pattern rules (Patterns). Order is kept because the last
// matching pattern wins.
type PermissionRule struct {
	Action   string
	Patterns []PatternRule
}

// JSONSchema is the whole schema of a rule.
func (PermissionRule) JSONSchema() map[string]any {
	actions := []any{ActionAllow, ActionAsk, ActionDeny}
	return map[string]any{"oneOf": []any{
		map[string]any{"type": "string", "enum": actions},
		map[string]any{
			"type":                 "object",
			"additionalProperties": map[string]any{"type": "string", "enum": actions},
		},
	}}
}

// MarshalJSON writes the action string or the ordered object.
func (r PermissionRule) MarshalJSON() ([]byte, error) {
	if r.Patterns == nil {
		return json.Marshal(r.Action)
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range r.Patterns {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(p.Pattern)
		v, _ := json.Marshal(p.Action)
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads the action string or the object, keeping key order.
func (r *PermissionRule) UnmarshalJSON(data []byte) error {
	*r = PermissionRule{}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case string:
		if !validAction(t) {
			return fmt.Errorf("invalid permission action %q", t)
		}
		r.Action = t
		return nil
	case json.Delim:
		if t != '{' {
			break
		}
		r.Patterns = []PatternRule{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return err
			}
			var action string
			if err := dec.Decode(&action); err != nil {
				return err
			}
			if !validAction(action) {
				return fmt.Errorf("invalid permission action %q for pattern %q", action, kt)
			}
			r.Patterns = append(r.Patterns, PatternRule{Pattern: kt.(string), Action: action})
		}
		if _, err := dec.Token(); err != nil && err != io.EOF {
			return err
		}
		return nil
	}
	return fmt.Errorf("permission rule must be an action string or an object of pattern to action")
}

func validAction(a string) bool {
	return a == ActionAllow || a == ActionAsk || a == ActionDeny
}
