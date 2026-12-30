package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

// Routes the page views use that api/openapi.json lists but the other methods
// do not call.
var (
	rPlugins       = route{"GET", "/api/plugin"}
	rSkillCreate   = route{"POST", "/api/skill"}
	rSkillInstall  = route{"POST", "/api/skill/install"}
	rSkillUpdate   = route{"PATCH", "/api/skill/{name}"}
	rMCPCreate     = route{"POST", "/api/mcp"}
	rMCPConnect    = route{"POST", "/api/mcp/{name}/connect"}
	rMCPDisconnect = route{"POST", "/api/mcp/{name}/disconnect"}
	rGraphStatus   = route{"GET", "/api/experimental/graph/status"}
)

// Experimental routes. The Core serves them (internal/api/findings, sbom and
// scans) and the Web_App calls them, but api/openapi.json does not describe
// them yet. openapi_coverage_test.go lists them in an allowlist and checks each
// against the Core source, so a route that leaves the Core fails the test.
var (
	rFindings  = route{"GET", "/api/experimental/findings"}
	rSBOMList  = route{"GET", "/api/experimental/sbom"}
	rSBOMAsset = route{"GET", "/api/experimental/sbom/{assetId}"}
	rScanners  = route{"GET", "/api/experimental/scans/scanners"}
	rScanRoots = route{"GET", "/api/experimental/scans/projects"}
)

// experimentalRoutes lists the routes that are absent from api/openapi.json.
var experimentalRoutes = []route{rFindings, rSBOMList, rSBOMAsset, rScanners, rScanRoots}

// pageRoutes lists the routes of this file that api/openapi.json describes.
var pageRoutes = []route{rPlugins, rSkillCreate, rSkillInstall, rSkillUpdate, rMCPCreate, rMCPConnect, rMCPDisconnect, rGraphStatus}

func init() { allRoutes = append(allRoutes, pageRoutes...) }

// PluginStatus is the state of one plugin.
type PluginStatus struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Tools    []string `json:"tools"`
	Hooks    []string `json:"hooks"`
	Restarts int      `json:"restarts"`
	Error    string   `json:"error,omitempty"`
}

// CreateSkill is the body of skill creation. Scope is "user" or "project".
type CreateSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Scope       string `json:"scope,omitempty"`
}

// InstallSkill is the body of a skill install from an index.
type InstallSkill struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// CreateMCP is the body of MCP server creation.
type CreateMCP struct {
	Name   string    `json:"name"`
	Server MCPServer `json:"server"`
}

// MCPServer is the definition of a new MCP server: Type "local" with Command,
// or "remote" with URL.
type MCPServer struct {
	Type    string   `json:"type,omitempty"`
	Command []string `json:"command,omitempty"`
	URL     string   `json:"url,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

// Evidence is one evidence reference of a finding.
type Evidence struct {
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	Line    int    `json:"line,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
}

// Finding is one security finding.
type Finding struct {
	ID          string     `json:"id"`
	RuleID      string     `json:"ruleId"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Type        string     `json:"type"`
	Severity    string     `json:"severity"`
	Status      string     `json:"status"`
	AssetID     string     `json:"assetId"`
	Source      string     `json:"source"`
	FirstSeen   string     `json:"firstSeen"`
	LastSeen    string     `json:"lastSeen"`
	Occurrences int        `json:"occurrences"`
	File        string     `json:"file,omitempty"`
	StartLine   int        `json:"startLine,omitempty"`
	Evidence    []Evidence `json:"evidence"`
	// Details are the type-specific details, such as the remediation.
	Details json.RawMessage `json:"details,omitempty"`
}

// FindingsPage is one page of findings.
type FindingsPage struct {
	Items      []Finding `json:"items"`
	NextCursor string    `json:"nextCursor,omitempty"`
	Truncated  bool      `json:"truncated"`
}

// SBOMAsset is the summary of the SBOM of one asset.
type SBOMAsset struct {
	AssetID      string         `json:"assetId"`
	PackageCount int            `json:"packageCount"`
	CreatedAt    string         `json:"createdAt"`
	Ecosystems   map[string]int `json:"ecosystems"`
}

// SBOMPackage is one package of an SBOM.
type SBOMPackage struct {
	Type      string   `json:"type,omitempty"`
	Name      string   `json:"name"`
	Version   string   `json:"version,omitempty"`
	Purl      string   `json:"purl,omitempty"`
	Ecosystem string   `json:"ecosystem,omitempty"`
	Licenses  []string `json:"licenses"`
	Locations []string `json:"locations"`
	// Properties carry scanner details such as `bellu-scan:relationship`
	// (direct or transitive).
	Properties map[string]string `json:"properties,omitempty"`
}

// ScanJob is the last run of a scanner.
type ScanJob struct {
	ID       string `json:"id"`
	Kind     string `json:"kind,omitempty"`
	Status   string `json:"status"`
	TargetID string `json:"targetId"`
	Reason   string `json:"reason,omitempty"`
}

// Scanner is one scanner adapter of the Core.
type Scanner struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Version string   `json:"version"`
	License string   `json:"license"`
	LastRun *ScanJob `json:"lastRun,omitempty"`
}

// ScannerPage is the scanner list.
type ScannerPage struct {
	Items       []Scanner `json:"items"`
	Unavailable []string  `json:"unavailableKinds,omitempty"`
	BelluScan   *struct {
		Available bool `json:"available"`
	} `json:"belluScan,omitempty"`
}

// ScanRoot is a project the scanners watch.
type ScanRoot struct {
	Path     string         `json:"path"`
	Source   string         `json:"source"`
	Status   string         `json:"status"`
	Percent  *int           `json:"percent,omitempty"`
	AutoScan bool           `json:"autoScan"`
	Error    string         `json:"error,omitempty"`
	Severity map[string]int `json:"severity"`
	// The latest scan: its id, when it ended, the engines with their state,
	// the warnings and the versions it ran with.
	ScanID          string             `json:"scanId,omitempty"`
	EndedAt         string             `json:"endedAt,omitempty"`
	Engines         []ScanEngineResult `json:"engines,omitempty"`
	Warnings        []string           `json:"warnings,omitempty"`
	ToolVersion     string             `json:"toolVersion,omitempty"`
	RulePackVersion string             `json:"rulePackVersion,omitempty"`
	DataSource      string             `json:"dataSource,omitempty"`
}

// ScanEngineResult is the state of one engine in a project's latest scan.
type ScanEngineResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// ScanRootPage is the list of scan roots. Available is false while bellu-scan
// cannot run.
type ScanRootPage struct {
	Items     []ScanRoot `json:"items"`
	Available bool       `json:"available"`
}

// FindingsQuery selects findings. Empty fields are not sent.
type FindingsQuery struct {
	Severity string
	Status   string
	// Type, Category, Source and Asset (the project) are the other filters the
	// Core applies (Requirement 21.126). Sort is the Core sort such as
	// `-last_seen`; when it is empty the Core uses its default.
	Type     string
	Category string
	Source   string
	Asset    string
	Sort     string
	Limit    int
	Cursor   string
}

// Plugins lists the plugins and their state.
func (c *Client) Plugins(ctx context.Context) ([]PluginStatus, error) {
	return listCall[PluginStatus](ctx, c, rPlugins, nil, nil)
}

// UpdateSkill turns a skill on or off.
func (c *Client) UpdateSkill(ctx context.Context, name string, enabled bool) (SkillInfo, error) {
	var v SkillInfo
	err := c.call(ctx, rSkillUpdate, []string{name}, nil, map[string]bool{"enabled": enabled}, &v)
	return v, err
}

// CreateSkill creates a skill.
func (c *Client) CreateSkill(ctx context.Context, in CreateSkill) (SkillInfo, error) {
	var v SkillInfo
	err := c.call(ctx, rSkillCreate, nil, nil, in, &v)
	return v, err
}

// InstallSkill installs a skill from an index.
func (c *Client) InstallSkill(ctx context.Context, in InstallSkill) (SkillInfo, error) {
	var v SkillInfo
	err := c.call(ctx, rSkillInstall, nil, nil, in, &v)
	return v, err
}

// CreateMCP adds an MCP server.
func (c *Client) CreateMCP(ctx context.Context, in CreateMCP) error {
	return c.call(ctx, rMCPCreate, nil, nil, in, nil)
}

// MCPConnect connects an MCP server.
func (c *Client) MCPConnect(ctx context.Context, name string) error {
	return c.call(ctx, rMCPConnect, []string{name}, nil, nil, nil)
}

// MCPDisconnect disconnects an MCP server.
func (c *Client) MCPDisconnect(ctx context.Context, name string) error {
	return c.call(ctx, rMCPDisconnect, []string{name}, nil, nil, nil)
}

// GraphStatus reads the security knowledge graph status as received.
func (c *Client) GraphStatus(ctx context.Context) (map[string]json.RawMessage, error) {
	var v map[string]json.RawMessage
	err := c.call(ctx, rGraphStatus, nil, nil, nil, &v)
	return v, err
}

// Findings lists one page of security findings.
func (c *Client) Findings(ctx context.Context, q FindingsQuery) (FindingsPage, error) {
	v := url.Values{}
	if q.Severity != "" {
		v.Set("severity", q.Severity)
	}
	if q.Status != "" {
		v.Set("status", q.Status)
	}
	for k, x := range map[string]string{"type": q.Type, "category": q.Category, "source": q.Source, "asset": q.Asset, "sort": q.Sort} {
		if x != "" {
			v.Set(k, x)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}
	var out FindingsPage
	err := c.call(ctx, rFindings, nil, v, nil, &out)
	return out, err
}

// SBOMAssets lists the assets that have an SBOM.
func (c *Client) SBOMAssets(ctx context.Context) ([]SBOMAsset, error) {
	var v struct {
		Items []SBOMAsset `json:"items"`
	}
	err := c.call(ctx, rSBOMList, nil, nil, nil, &v)
	return v.Items, err
}

// SBOMPackages lists the packages of one asset, at most limit.
func (c *Client) SBOMPackages(ctx context.Context, assetID string, limit int) ([]SBOMPackage, error) {
	var v struct {
		Items []SBOMPackage `json:"items"`
	}
	err := c.call(ctx, rSBOMAsset, []string{assetID}, query("limit", strconv.Itoa(limit)), nil, &v)
	return v.Items, err
}

// Scanners lists the scanners.
func (c *Client) Scanners(ctx context.Context) (ScannerPage, error) {
	var v ScannerPage
	err := c.call(ctx, rScanners, nil, nil, nil, &v)
	return v, err
}

// ScanRoots lists the projects the scanners watch.
func (c *Client) ScanRoots(ctx context.Context) (ScanRootPage, error) {
	var v ScanRootPage
	err := c.call(ctx, rScanRoots, nil, nil, nil, &v)
	return v, err
}
