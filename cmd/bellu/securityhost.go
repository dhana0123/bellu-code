package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	apiscans "github.com/dhana0123/bellu-code/internal/api/scans"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/securitymcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// findingUpdateInterval coalesces finding.updated events.
const findingUpdateInterval = 250 * time.Millisecond

// agentStatuses are the statuses an agent may set with findings update.
// resolved is set only by a rescan that no longer reports the finding.
var agentStatuses = map[findings.Status]bool{
	findings.StatusOpen: true, findings.StatusInProgress: true,
	findings.StatusIgnored: true, findings.StatusAcceptedRisk: true,
	findings.StatusCompleted: true,
}

// graphToolOps maps a graph tool operation to the MCP tool that serves it. It
// is an allow-list: annotate_entity and every other write is not reachable.
var graphToolOps = func() map[string]string {
	m := map[string]string{}
	for _, op := range tool.GraphOps {
		m[op] = op
	}
	return m
}()

// securityHost is the tool.SecurityHost of the server. The findings wiring and
// the graph engine open after the tools are built, so both are bound late.
type securityHost struct {
	// projectDir is the project folder. A session working in a git worktree
	// under worktreeBase belongs to it.
	projectDir, worktreeBase string
	// connect opens the read-role MCP session; tests replace it.
	connect func(context.Context, graph.Engine) (*mcp.ClientSession, error)
	// submit, when set, replaces the project scan service; tests set it.
	submit apiscans.ProjectSubmitter

	mu      sync.Mutex
	fnd     *findingsWiring
	engine  graph.Engine
	session *mcp.ClientSession
	sessFor graph.Engine
}

var _ tool.SecurityHost = (*securityHost)(nil)

func newSecurityHost(projectDir, worktreeBase string) *securityHost {
	return &securityHost{projectDir: projectDir, worktreeBase: worktreeBase, connect: graph.ConnectMCP}
}

// bind sets the findings wiring and the graph engine, once they are open.
func (h *securityHost) bind(fnd *findingsWiring, engine graph.Engine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fnd, h.engine = fnd, engine
}

func (h *securityHost) state() (*findingsWiring, graph.Engine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fnd, h.engine
}

func graphReady(e graph.Engine) bool { return e != nil && graph.StateOf(e).Kind == graph.StateReady }

// Available reports whether a tool kind works now. findings needs the store,
// sbom needs the store and the graph engine that serves it, graph needs the
// engine.
func (h *securityHost) Available(kind string) bool {
	fnd, eng := h.state()
	switch kind {
	case tool.FindingsName:
		return fnd != nil && fnd.store != nil
	case tool.SBOMName:
		return fnd != nil && graphReady(eng)
	case tool.GraphName:
		return graphReady(eng)
	}
	return false
}

// projectRoot maps a session folder to its project: a git worktree of the
// project resolves to the project folder.
func (h *securityHost) projectRoot(root string) string {
	if root == "" {
		return h.projectDir
	}
	if h.worktreeBase != "" {
		if rel, err := filepath.Rel(h.worktreeBase, root); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return h.projectDir
		}
	}
	return root
}

func (h *securityHost) Call(ctx context.Context, req tool.SecurityCall) (string, bool) {
	switch req.Kind {
	case tool.FindingsName:
		return h.findings(ctx, req)
	case tool.SBOMName:
		return h.sbom(ctx, req)
	case tool.GraphName:
		return h.graph(ctx, req)
	}
	return "unknown security tool " + req.Kind, true
}

func fail(format string, args ...any) (string, bool) { return fmt.Sprintf(format, args...), true }

func (h *securityHost) assetID(root string) (string, error) {
	return belluscan.TargetID(h.projectRoot(root))
}

// pick returns the allowed keys of args, so an extra field cannot reach the MCP tool.
func pick(args map[string]json.RawMessage, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := args[k]; ok && string(v) != "null" {
			out[k] = v
		}
	}
	return out
}

func parseArgs(raw json.RawMessage) (map[string]json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if len(raw) == 0 || string(raw) == "null" {
		return m, nil
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	return m, nil
}

func (h *securityHost) findings(ctx context.Context, req tool.SecurityCall) (string, bool) {
	fnd, _ := h.state()
	if fnd == nil || fnd.store == nil {
		return fail("findings are not enabled on this server")
	}
	args, err := parseArgs(req.Args)
	if err != nil {
		return fail("%v", err)
	}
	switch req.Op {
	case "list":
		out := pick(args, "severity", "status", "type", "search", "limit", "asset_id")
		if _, ok := out["asset_id"]; !ok {
			asset, err := h.assetID(req.Root)
			if err != nil {
				return fail("project folder: %v", err)
			}
			out["asset_id"] = asset
		}
		text, isErr := h.callMCP(ctx, securitymcp.ListFindings, out)
		if !isErr && strings.Contains(text, `"items":[]`) {
			text = "No findings match for this project yet. Run a scan from Scanners or call findings with op rescan.\n" + text
		}
		return text, isErr
	case "get":
		return h.callMCP(ctx, securitymcp.GetFinding, pick(args, "id"))
	case "update":
		return h.updateFinding(ctx, fnd, req, args)
	case "rescan":
		return h.rescan(ctx, fnd, req)
	}
	return fail("unknown findings operation %q", req.Op)
}

func (h *securityHost) updateFinding(ctx context.Context, fnd *findingsWiring, req tool.SecurityCall, args map[string]json.RawMessage) (string, bool) {
	var in struct {
		ID, Status, Reason string
	}
	for k, dst := range map[string]*string{"id": &in.ID, "status": &in.Status, "reason": &in.Reason} {
		if v, ok := args[k]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return fail("invalid %s: %v", k, err)
			}
		}
	}
	if in.ID == "" {
		return fail("invalid id: required")
	}
	to := findings.Status(in.Status)
	if to == findings.StatusResolved {
		return fail("resolved is set only by a rescan that no longer reports the finding; use findings with op rescan")
	}
	if !agentStatuses[to] {
		return fail("invalid status %q: use open, in_progress, ignored, accepted_risk or completed", in.Status)
	}
	f, _, err := fnd.store.Get(ctx, in.ID)
	if err != nil {
		if errors.Is(err, findings.ErrNotFound) {
			return fail("finding %q not found", in.ID)
		}
		return fail("finding %q: %v", in.ID, err)
	}
	asset, err := h.assetID(req.Root)
	if err != nil {
		return fail("project folder: %v", err)
	}
	if f.AssetID != asset {
		return fail("finding belongs to another project")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" && to == findings.StatusInProgress {
		reason = "agent working on it in session " + req.SessionID
	}
	if err := fnd.store.SetStatus(ctx, in.ID, to, findings.Actor{ID: "agent:" + req.SessionID}, reason, nil); err != nil {
		switch {
		case errors.Is(err, findings.ErrTransition):
			return fail("finding %s is %s and cannot become %s. From open or in_progress: the other of the two, ignored, accepted_risk or completed. From ignored, accepted_risk or completed: open", in.ID, f.Status, to)
		case errors.Is(err, findings.ErrInvalid):
			return fail("%v", err)
		}
		return fail("update finding: %v", err)
	}
	b, _ := json.Marshal(map[string]any{"id": in.ID, "status": string(to), "previous": string(f.Status)})
	return string(b), false
}

func (h *securityHost) rescan(ctx context.Context, fnd *findingsWiring, req tool.SecurityCall) (string, bool) {
	sub := h.submit
	if sub == nil {
		sub = fnd.projectSubmitter()
	}
	if sub == nil {
		return fail("scanning is not available: bellu-scan is not enabled on this server")
	}
	// A full scan: a scan of a subset of engines never resolves findings.
	s, err := sub.SubmitWith(ctx, h.projectRoot(req.Root), belluscan.SubmitOptions{Force: true})
	if err != nil {
		return fail("rescan: %v", err)
	}
	if s.Skipped {
		return `{"status":"skipped"}`, false
	}
	b, _ := json.Marshal(map[string]string{"scan_id": s.ScanID, "status": "queued"})
	return string(b), false
}

func (h *securityHost) sbom(ctx context.Context, req tool.SecurityCall) (string, bool) {
	args, err := parseArgs(req.Args)
	if err != nil {
		return fail("%v", err)
	}
	out := pick(args, "search", "limit", "asset_id")
	if _, ok := out["asset_id"]; !ok {
		asset, err := h.assetID(req.Root)
		if err != nil {
			return fail("project folder: %v", err)
		}
		out["asset_id"] = asset
	}
	text, isErr := h.callMCP(ctx, securitymcp.GetSBOM, out)
	if isErr {
		if strings.Contains(text, "no sbom for asset") {
			return "No SBOM for this project yet. Run a scan from Scanners.", true
		}
		return text, true
	}
	// A search that names one package adds that package's known vulnerabilities.
	var sum struct {
		Packages []struct{ Purl, Version string } `json:"packages"`
	}
	if _, has := out["search"]; has && json.Unmarshal([]byte(text), &sum) == nil && len(sum.Packages) == 1 && sum.Packages[0].Purl != "" {
		cve, cerr := h.callMCP(ctx, securitymcp.QueryCVE, map[string]any{"purl": sum.Packages[0].Purl, "version": sum.Packages[0].Version})
		if !cerr {
			text = `{"sbom":` + text + `,"vulnerabilities":` + cve + `}`
		}
	}
	return text, false
}

func (h *securityHost) graph(ctx context.Context, req tool.SecurityCall) (string, bool) {
	name, ok := graphToolOps[req.Op]
	if !ok {
		return fail("graph operation %q is not available; read operations only: %s", req.Op, strings.Join(tool.GraphOps, ", "))
	}
	var args map[string]any
	if len(req.Args) > 0 && string(req.Args) != "null" {
		if err := json.Unmarshal(req.Args, &args); err != nil {
			return fail("invalid args: %v", err)
		}
	}
	return h.callMCP(ctx, name, args)
}

// callMCP calls a tool on the cached read-role session, opening it first and
// once more after a transport failure.
func (h *securityHost) callMCP(ctx context.Context, name string, args map[string]any) (string, bool) {
	const unavailable = "the knowledge graph is not available"
	for attempt := 0; attempt < 2; attempt++ {
		s, err := h.mcpSession()
		if err != nil {
			return unavailable, true
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			if ctx.Err() != nil {
				return fail("%v", ctx.Err())
			}
			h.dropSession(s)
			if attempt == 1 {
				return fail("%s: %v", name, err)
			}
			continue
		}
		var sb strings.Builder
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				sb.WriteString(t.Text)
			}
		}
		return sb.String(), res.IsError
	}
	return unavailable, true
}

func (h *securityHost) mcpSession() (*mcp.ClientSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !graphReady(h.engine) {
		return nil, graph.ErrUnavailable
	}
	if h.session != nil && h.sessFor == h.engine {
		return h.session, nil
	}
	if h.session != nil {
		_ = h.session.Close()
		h.session = nil
	}
	s, err := h.connect(context.Background(), h.engine)
	if err != nil {
		return nil, err
	}
	h.session, h.sessFor = s, h.engine
	return s, nil
}

func (h *securityHost) dropSession(s *mcp.ClientSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session == s {
		h.session = nil
	}
	_ = s.Close()
}

// close ends the cached session.
func (h *securityHost) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session != nil {
		_ = h.session.Close()
		h.session = nil
	}
}

// publishFindingUpdates publishes finding.updated {ids, asset_id} on bus for
// the status changes of st, one event per asset every interval at most. It
// returns when ctx ends or st closes its channel.
func publishFindingUpdates(ctx context.Context, st *findings.Store, bus *event.Bus, interval time.Duration) {
	ch := st.Subscribe()
	pending := map[string][]string{} // asset -> ids
	seen := map[string]bool{}
	var tick <-chan time.Time
	var timer *time.Timer
	flush := func() {
		for asset, ids := range pending {
			_, _ = bus.PublishJSON(event.TypeFindingUpdated, struct {
				IDs     []string `json:"ids"`
				AssetID string   `json:"asset_id,omitempty"`
			}{ids, asset})
		}
		pending, seen, tick = map[string][]string{}, map[string]bool{}, nil
	}
	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case c, ok := <-ch:
			if !ok {
				if timer != nil {
					timer.Stop()
				}
				flush()
				return
			}
			if !seen[c.ID] {
				seen[c.ID] = true
				pending[c.AssetID] = append(pending[c.AssetID], c.ID)
			}
			if tick == nil {
				timer = time.NewTimer(interval)
				tick = timer.C
			}
		case <-tick:
			flush()
		}
	}
}
