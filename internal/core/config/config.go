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
	"regexp"
	"strconv"
	"strings"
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
	Schema         string               `json:"$schema,omitempty" description:"JSON schema reference for configuration validation"`
	Model          string               `json:"model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$" description:"Default model as provider/model, optionally followed by #variant"`
	SmallModel     string               `json:"small_model,omitempty" jsonschema:"pattern=^[^/#]+/[^#]+(#[^#]+)?$" description:"Model used for small tasks such as titles"`
	DefaultAgent   string               `json:"default_agent,omitempty" description:"Default primary agent when no session agent is selected"`
	Agents         map[string]Agent     `json:"agents,omitempty" description:"Built-in agent overrides and custom agent definitions"`
	Permissions    Permissions          `json:"permissions,omitempty" description:"Tool permission rules: tool name (or *) to an action or to an ordered map of glob pattern to action; the last matching pattern wins"`
	Providers      map[string]Provider  `json:"providers,omitempty" description:"Provider configuration by provider id"`
	MCP            map[string]MCPServer `json:"mcp,omitempty" description:"MCP servers by name"`
	Plugins        map[string]Plugin    `json:"plugins,omitempty" description:"Plugins by name: local programs that add tools and hooks, spoken to with JSON-RPC over stdin and stdout"`
	Skills         []string             `json:"skills,omitempty" description:"Extra folders to discover skills in"`
	DisabledSkills []string             `json:"disabled_skills,omitempty" description:"Names of skills that are turned off: listed as not enabled and never offered to the skill tool"`
	Commands       map[string]Command   `json:"commands,omitempty" description:"Named slash command definitions"`
	Instructions   []string             `json:"instructions,omitempty" description:"Extra paths supplying ambient instructions"`
	Compaction     *Compaction          `json:"compaction,omitempty" description:"Conversation compaction behavior"`
	Shell          string               `json:"shell,omitempty" description:"Default shell for the shell tool"`
	Username       string               `json:"username,omitempty" description:"Username shown in conversations"`
	Update         string               `json:"update,omitempty" jsonschema:"enum=disable|notify|auto" description:"Disable updates, notify when one is available, or install automatically"`
	Server         *Server              `json:"server,omitempty" description:"HTTP listener settings"`
	Endpoints      *Endpoints           `json:"endpoints,omitempty" description:"Bellu service endpoints; a feature whose endpoint is unset is disabled"`
	Runtime        *Runtime             `json:"runtime,omitempty" description:"Model request runtime limits"`
	Paths          *Paths               `json:"paths,omitempty" description:"Filesystem access settings for tools"`
	Scanner        *Scanner             `json:"scanner,omitempty" description:"Bellu_Scan settings"`
	BSKG           *BSKG                `json:"bskg,omitempty" description:"Bellu Security Knowledge Graph lookup settings"`
	Intel          *Intel               `json:"intel,omitempty" description:"Bellu Intel sign-in settings"`
	Vuln           *Vuln                `json:"vuln,omitempty" description:"Vulnerability source settings: own Bellu Graph URL and network lookups"`
	Snapshot       *SnapshotSettings    `json:"snapshot,omitempty" description:"Workspace snapshots for undoing the agent's file changes"`
	ToolOutput     *ToolOutput          `json:"tool_output,omitempty" description:"Size limits of the tool output sent to the model; longer output is cut and saved to a file"`
	Codemode       *Codemode            `json:"codemode,omitempty" description:"Codemode: the model writes one JavaScript program that calls tools and gets back only its result"`
	WebSearch      *WebSearch           `json:"websearch,omitempty" description:"Web search: false turns the websearch tool off, {\"provider\": \"exa\"} or {\"provider\": \"tavily\"} picks the backend; unset asks the user on first use"`
	Formatters     *Formatters          `json:"formatters,omitempty" description:"Format files after the agent writes them: unset or false runs none, true enables the built-in formatters whose tools are found, an object enables them plus its named entries (command, extensions, environment, disabled)"`
}

// WebSearch is the websearch key: WebSearchOff for JSON false, otherwise
// the backend id of {"provider": id}. It is one value, so a later layer
// replaces it whole when layers merge.
type WebSearch string

// WebSearchOff is the websearch value of JSON false.
const WebSearchOff WebSearch = "off"

// webSearchProviders are the backends the provider form may name.
var webSearchProviders = []string{"exa", "tavily"}

// JSONSchema is the whole schema of the value.
func (WebSearch) JSONSchema() map[string]any {
	enum := make([]any, len(webSearchProviders))
	for i, p := range webSearchProviders {
		enum[i] = p
	}
	return map[string]any{"oneOf": []any{
		map[string]any{"type": "boolean", "enum": []any{false}},
		map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"provider": map[string]any{"type": "string", "enum": enum}},
			"required":             []any{"provider"},
			"additionalProperties": false,
		},
	}}
}

// MarshalJSON writes false or {"provider": id}.
func (w WebSearch) MarshalJSON() ([]byte, error) {
	if w == WebSearchOff {
		return []byte("false"), nil
	}
	if !validWebSearchProvider(string(w)) {
		return nil, fmt.Errorf("invalid websearch provider %q", string(w))
	}
	return json.Marshal(map[string]string{"provider": string(w)})
}

// UnmarshalJSON reads false or {"provider": id}.
func (w *WebSearch) UnmarshalJSON(data []byte) error {
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		if b {
			return fmt.Errorf("websearch must be false or an object with a provider")
		}
		*w = WebSearchOff
		return nil
	}
	var obj struct {
		Provider string `json:"provider"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&obj); err != nil || !validWebSearchProvider(obj.Provider) {
		return fmt.Errorf("websearch must be false or {\"provider\": %q}", strings.Join(webSearchProviders, "|"))
	}
	*w = WebSearch(obj.Provider)
	return nil
}

func validWebSearchProvider(p string) bool {
	for _, v := range webSearchProviders {
		if p == v {
			return true
		}
	}
	return false
}

// WebSearchChoice returns the websearch value: "" when unset, "off", or a
// backend id.
func (c Config) WebSearchChoice() string {
	if c.WebSearch == nil {
		return ""
	}
	return string(*c.WebSearch)
}

// ToolOutput limits the tool output the model receives. Output over either
// limit is cut to whole lines and the full text is saved under the data folder.
type ToolOutput struct {
	MaxLines int `json:"max_lines,omitempty" jsonschema:"minimum=1;default=2000" description:"Most lines of one tool output sent to the model"`
	MaxBytes int `json:"max_bytes,omitempty" jsonschema:"minimum=1;default=51200" description:"Most bytes of one tool output sent to the model"`
}

// ToolOutputLimits returns tool_output.max_lines and tool_output.max_bytes;
// an unset or non-positive value takes its default.
func (c Config) ToolOutputLimits() (lines, bytes int) {
	lines, bytes = DefaultToolOutputLines, DefaultToolOutputBytes
	if t := c.ToolOutput; t != nil {
		if t.MaxLines > 0 {
			lines = t.MaxLines
		}
		if t.MaxBytes > 0 {
			bytes = t.MaxBytes
		}
	}
	return lines, bytes
}

// SubagentDepth returns runtime.subagent_depth, or its default.
func (c Config) SubagentDepth() int {
	if c.Runtime != nil && c.Runtime.SubagentDepth != nil {
		return *c.Runtime.SubagentDepth
	}
	return DefaultSubagentDepth
}

// SnapshotSettings controls workspace snapshots.
type SnapshotSettings struct {
	Enabled *bool `json:"enabled,omitempty" jsonschema:"default=true" description:"Record the work tree of git projects at each agent step so changes can be shown and undone"`
}

// Codemode configures the codemode tool. Wrapped tools are not offered to
// the model directly; a codemode program calls them instead.
type Codemode struct {
	Enabled *bool    `json:"enabled,omitempty" jsonschema:"default=true" description:"Offer the codemode tool when it has tools to wrap"`
	MCP     *bool    `json:"mcp,omitempty" jsonschema:"default=true" description:"Wrap the tools of MCP servers behind codemode"`
	Tools   []string `json:"tools,omitempty" description:"Built-in tool names to wrap behind codemode as well; by default built-in tools stay direct calls"`
}

// CodemodeOn reports codemode.enabled (default true).
func (c Config) CodemodeOn() bool {
	return c.Codemode == nil || c.Codemode.Enabled == nil || *c.Codemode.Enabled
}

// CodemodeMCP reports codemode.mcp (default true).
func (c Config) CodemodeMCP() bool {
	return c.Codemode == nil || c.Codemode.MCP == nil || *c.Codemode.MCP
}

// CodemodeTools returns codemode.tools (default none).
func (c Config) CodemodeTools() []string {
	if c.Codemode == nil {
		return nil
	}
	return c.Codemode.Tools
}

// SnapshotsEnabled reports snapshot.enabled (default true).
func (c Config) SnapshotsEnabled() bool {
	return c.Snapshot == nil || c.Snapshot.Enabled == nil || *c.Snapshot.Enabled
}

// Agent configures a built-in or custom agent.
type Agent struct {
	Label       string          `json:"label,omitempty" description:"Name the UI shows for the agent; the agent id stays the same"`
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
	Auto          *bool          `json:"auto,omitempty" jsonschema:"default=true" description:"Compact automatically when the context window is nearly full"`
	ReserveTokens *ReserveTokens `json:"reserve_tokens,omitempty" description:"Tokens kept free below the model context window, as a token count or a share such as \"10%\"; unset keeps 15% of the window and at least 16000 tokens on windows of 32000 or more. A value not smaller than the window is ignored"`
	KeepTokens    *int           `json:"keep_tokens,omitempty" jsonschema:"minimum=0;maximum=100000;default=15000" description:"Tokens of the newest messages kept word for word when compacting"`
	Precompute    *bool          `json:"precompute,omitempty" jsonschema:"default=false" description:"Write the summary in the background before the context window is full"`
}

// ReserveTokens is compaction.reserve_tokens: a token count such as "20000"
// (written as the JSON number 20000) or a share of the window such as "10%"
// (written as the JSON string "10%"). The value is kept in this text form so a
// later layer replaces it whole when layers merge.
type ReserveTokens string

// reservePercent matches the share form of ReserveTokens.
var reservePercent = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?%$`)

// Tokens returns the token count, or ok false when r is a share.
func (r ReserveTokens) Tokens() (n int, ok bool) {
	n, err := strconv.Atoi(string(r))
	return n, err == nil && n >= 0
}

// Percent returns the share of the window in percent, or ok false when r is
// a token count.
func (r ReserveTokens) Percent() (p float64, ok bool) {
	if !reservePercent.MatchString(string(r)) {
		return 0, false
	}
	p, err := strconv.ParseFloat(strings.TrimSuffix(string(r), "%"), 64)
	return p, err == nil
}

// JSONSchema is the whole schema of the value.
func (ReserveTokens) JSONSchema() map[string]any {
	return map[string]any{"oneOf": []any{
		map[string]any{"type": "integer", "minimum": 0},
		map[string]any{"type": "string", "pattern": reservePercent.String()},
	}}
}

// MarshalJSON writes a token count as a number and a share as a string.
func (r ReserveTokens) MarshalJSON() ([]byte, error) {
	if n, ok := r.Tokens(); ok {
		return json.Marshal(n)
	}
	if _, ok := r.Percent(); ok {
		return json.Marshal(string(r))
	}
	return nil, fmt.Errorf("invalid compaction.reserve_tokens %q", string(r))
}

// UnmarshalJSON reads a non-negative integer or a string such as "10%".
func (r *ReserveTokens) UnmarshalJSON(data []byte) error {
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		if n < 0 {
			return fmt.Errorf("compaction.reserve_tokens must not be negative")
		}
		*r = ReserveTokens(strconv.Itoa(n))
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if _, ok := ReserveTokens(s).Percent(); ok {
			*r = ReserveTokens(s)
			return nil
		}
	}
	return fmt.Errorf("compaction.reserve_tokens must be a token count or a share such as \"10%%\"")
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
	// MaxTokensField is "max_tokens" or "max_completion_tokens".
	MaxTokensField string `json:"max_tokens_field,omitempty" jsonschema:"enum=max_tokens,enum=max_completion_tokens"`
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

// Plugin is a local program that adds tools and takes part in hook points.
type Plugin struct {
	Command  []string          `json:"command" jsonschema:"required;minItems=1" description:"Command and arguments that start the plugin"`
	Cwd      string            `json:"cwd,omitempty" description:"Working directory; the project folder by default"`
	Env      map[string]string `json:"env,omitempty" description:"Variables added to the plugin's environment"`
	Enabled  *bool             `json:"enabled,omitempty" jsonschema:"default=true"`
	Timeout  int               `json:"timeout,omitempty" jsonschema:"minimum=1;maximum=3600;default=60" description:"Seconds allowed for one tool call"`
	ShellEnv bool              `json:"shell_env,omitempty" description:"Let the plugin use the shell.before hook, which can change the folder and environment of every shell command"`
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

// Endpoints are the Bellu service URLs. Only Update and Release have built-in defaults.
type Endpoints struct {
	Inference string `json:"inference,omitempty" jsonschema:"pattern=^https?://" description:"Inference endpoint of the Bellu-hosted provider"`
	Catalog   string `json:"catalog,omitempty" jsonschema:"pattern=^https?://" description:"Model_Catalog source URL"`
	Update    string `json:"update,omitempty" jsonschema:"pattern=^https?://;default=https://api.github.com/repos/dhana0123/bellu-code/releases/latest" description:"Update API endpoint: JSON with a version (or a GitHub release with tag_name)"`
	Install   string `json:"install,omitempty" jsonschema:"pattern=^https?://" description:"Install script URL"`
	Release   string `json:"release,omitempty" jsonschema:"pattern=^https?://;default=https://github.com/dhana0123/bellu-code/releases" description:"Release location"`
	Console   string `json:"console,omitempty" jsonschema:"pattern=^https?://" description:"Console link target shown in the app"`
	Account   string `json:"account,omitempty" jsonschema:"pattern=^https?://" description:"Account link target shown in the app"`
}

// Runtime limits model requests.
type Runtime struct {
	StreamIdleTimeoutS int  `json:"stream_idle_timeout_s,omitempty" jsonschema:"minimum=10;maximum=600;default=120" description:"Seconds without a stream part before the request fails"`
	MaxRetries         *int `json:"max_retries,omitempty" jsonschema:"minimum=0;maximum=10;default=10" description:"Retries per step after the first request for retryable errors"`
	SubagentDepth      *int `json:"subagent_depth,omitempty" jsonschema:"minimum=0;maximum=5;default=1" description:"How many levels of subagent sessions may be nested below a session; 0 turns subagents off"`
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

// Intel configures the Bellu Intel service used to sign in.
type Intel struct {
	URL string `json:"url,omitempty" jsonschema:"pattern=^https?://;default=https://intel.belluai.com" description:"Bellu Intel base URL; https, or http for a loopback host"`
}

// Vuln configures where vulnerability data comes from.
type Vuln struct {
	GraphURL      string `json:"graph_url,omitempty" jsonschema:"pattern=^https?://" description:"Own Bellu Graph base URL, at most 2048 characters; https, or http for a loopback host"`
	OnlineLookups *bool  `json:"online_lookups,omitempty" description:"Allow network vulnerability lookups; unset means on"`
}

// BSKG configures lookups against the Bellu Security Knowledge Graph.
type BSKG struct {
	URL               string `json:"url,omitempty" jsonschema:"pattern=^https?://"`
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
