package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/redact"
	"github.com/google/jsonschema-go/jsonschema"
)

// Names of the security tools.
const (
	FindingsName = "findings"
	SBOMName     = "sbom"
	GraphName    = "graph"
)

// Security tool kinds and operations.
const (
	opList    = "list"
	opGet     = "get"
	opUpdate  = "update"
	opRescan  = "rescan"
	opSummary = "get"
)

// Permission targets of the findings tool. Rules on the findings key match
// them: read operations, and the write operations update and rescan.
const (
	FindingsRead   = "read"
	FindingsUpdate = "update"
	FindingsRescan = "rescan"
)

// GraphOps are the read operations of the graph tool.
var GraphOps = []string{"describe_schema", "find_entities", "get_entity", "get_neighbors", "find_path", "impact_of", "reachable_vulns", "blast_radius"}

// SecurityHost runs the security tools against the stores and the graph engine.
// The server implements it; without it the tools are not offered.
type SecurityHost interface {
	// Available reports whether a tool kind ("findings", "sbom" or "graph") works now.
	Available(kind string) bool
	// Call runs one operation and returns its text, and whether it failed.
	Call(ctx context.Context, req SecurityCall) (text string, isError bool)
}

// SecurityCall is one operation of a security tool.
type SecurityCall struct {
	Kind, Op  string          // tool and operation
	Root      string          // session project folder (worktree aware)
	SessionID string          // calling session
	Args      json.RawMessage // the operation's arguments, without op
}

// Security is one of the findings, sbom and graph tools.
type Security struct {
	kind  string
	host  SecurityHost
	paths *Paths
}

var (
	_ Offerer = (*Security)(nil)
	_ Rooted  = (*Security)(nil)
)

// NewFindings builds the findings tool.
func NewFindings(h SecurityHost) *Security { return &Security{kind: FindingsName, host: h} }

// NewSBOM builds the sbom tool.
func NewSBOM(h SecurityHost) *Security { return &Security{kind: SBOMName, host: h} }

// NewGraph builds the graph tool.
func NewGraph(h SecurityHost) *Security { return &Security{kind: GraphName, host: h} }

// WithPaths returns the tool working for the project folder of p.
func (s *Security) WithPaths(p *Paths) Tool { c := *s; c.paths = p; return &c }

func (s *Security) Name() string { return s.kind }

// Offered reports whether the host has the backing store or engine ready.
func (s *Security) Offered() bool { return s.host != nil && s.host.Available(s.kind) }

func (s *Security) Description() string {
	switch s.kind {
	case FindingsName:
		return "Read and progress the security findings of this project.\n" +
			"- list: filters severity, status, type, search (title, rule id, description, file) and limit.\n" +
			"- get: one finding by `id`, with description, evidence (file, line, excerpt) and status history.\n" +
			"- update: set the finding `id` to `status` (in_progress, open, ignored, accepted_risk or completed) with a `reason`. " +
			"Use completed once you have fixed the finding; a later rescan does not reopen it. " +
			"`resolved` is never set by hand: a rescan sets it when the scanner no longer reports the finding.\n" +
			"- rescan: scan the project again so fixed findings resolve.\n" +
			"`asset_id` defaults to this project. `update` and `rescan` change state; only agents that are offered them may use them."
	case SBOMName:
		return "Read the SBOM of this project: package count, ecosystems and licenses, and the packages filtered by `search` (name or purl). " +
			"When `search` names one package and the CVE database is installed, its known vulnerabilities are listed with severity, fixed versions and KEV flag. Read-only."
	default:
		return "Query the knowledge graph (code graph and cloud entities), read-only. Pass `op` and its arguments in `args`. Operations: " +
			strings.Join(GraphOps, ", ") + ". Use describe_schema first to see the entity types and fields."
	}
}

func (s *Security) InputSchema() *jsonschema.Schema {
	str := func(d string) *jsonschema.Schema { return &jsonschema.Schema{Type: "string", Description: d} }
	enum := func(d string, vals ...string) *jsonschema.Schema {
		e := make([]any, len(vals))
		for i, v := range vals {
			e[i] = v
		}
		return &jsonschema.Schema{Type: "string", Description: d, Enum: e}
	}
	switch s.kind {
	case FindingsName:
		return &jsonschema.Schema{Type: "object", Required: []string{"op"}, Properties: map[string]*jsonschema.Schema{
			"op":       enum("Operation", opList, opGet, opUpdate, opRescan),
			"id":       str("Finding id (get, update)"),
			"status":   enum("Filter (list) or the new status (update)", "open", "in_progress", "resolved", "ignored", "accepted_risk", "completed"),
			"reason":   str("Why the status changes (update)"),
			"severity": enum("Filter (list)", "critical", "high", "medium", "low", "info"),
			"type":     str("Finding type filter (list), like vulnerability, secret or code_vulnerability"),
			"search":   str("Text filter (list)"),
			"limit":    {Type: "integer", Description: "Maximum rows (list)"},
			"asset_id": str("Another asset; defaults to this project"),
		}}
	case SBOMName:
		return &jsonschema.Schema{Type: "object", Required: []string{"op"}, Properties: map[string]*jsonschema.Schema{
			"op":       enum("Operation (only get)", opSummary),
			"search":   str("Package name or purl filter"),
			"limit":    {Type: "integer", Description: "Maximum packages"},
			"asset_id": str("Another asset; defaults to this project"),
		}}
	default:
		return &jsonschema.Schema{Type: "object", Required: []string{"op"}, Properties: map[string]*jsonschema.Schema{
			"op":   enum("Operation", GraphOps...),
			"args": {Type: "object", Description: "Arguments of the operation"},
		}}
	}
}

type securityInput struct {
	Op string `json:"op"`
}

// Target maps a findings call to read, update or rescan, and the other tools
// to their own name.
func (s *Security) Target(input json.RawMessage) (Target, error) {
	if s.kind != FindingsName {
		return Target{Kind: TargetName, Value: s.kind}, nil
	}
	var in securityInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	switch in.Op {
	case opUpdate:
		return Target{Kind: TargetName, Value: FindingsUpdate}, nil
	case opRescan:
		return Target{Kind: TargetName, Value: FindingsRescan}, nil
	}
	return Target{Kind: TargetName, Value: FindingsRead}, nil
}

func (s *Security) Run(ctx context.Context, call Call) (Result, error) {
	if s.host == nil || !s.host.Available(s.kind) {
		return ErrorResult("%s", unavailableText(s.kind)), nil
	}
	var fields map[string]json.RawMessage
	if len(call.Input) > 0 {
		if err := json.Unmarshal(call.Input, &fields); err != nil {
			return ErrorResult("invalid arguments: %v", err), nil
		}
	}
	var op string
	if raw, ok := fields["op"]; ok {
		if err := json.Unmarshal(raw, &op); err != nil {
			return ErrorResult("invalid op: %v", err), nil
		}
	}
	if op == "" && s.kind == SBOMName {
		op = opSummary
	}
	var args json.RawMessage
	if s.kind == GraphName {
		args = fields["args"]
	} else {
		delete(fields, "op")
		b, _ := json.Marshal(fields)
		args = b
	}
	root := ""
	if s.paths != nil {
		root = s.paths.Root()
	}
	text, isErr := s.host.Call(ctx, SecurityCall{Kind: s.kind, Op: op, Root: root, SessionID: call.SessionID, Args: args})
	out, err := redact.Text(strings.ToValidUTF8(text, ""))
	if err != nil {
		out = redact.FailedPlaceholder
	}
	return Result{Text: out, IsError: isErr}, nil
}

func unavailableText(kind string) string {
	switch kind {
	case GraphName:
		return "the knowledge graph is not available"
	case FindingsName:
		return "findings are not enabled on this server"
	}
	return fmt.Sprintf("%s is not enabled on this server", kind)
}
