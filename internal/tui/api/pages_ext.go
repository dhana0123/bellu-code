package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Experimental routes of the Web_App pages of Requirement 21.125 to 21.135.
// The Core serves them from internal/api/{findings,bom,scans}; api/openapi.json
// does not describe them yet, so openapi_coverage_test.go allowlists each one.
var (
	rFindingStatus = route{"POST", "/api/experimental/findings/{id}/status"}
	rBOMAI         = route{"GET", "/api/experimental/bom/ai"}
	rBOMCloud      = route{"GET", "/api/experimental/bom/cloud"}
	rScanEnqueue   = route{"POST", "/api/experimental/scans"}
	rScanProject   = route{"POST", "/api/experimental/scans/projects"}
	rScanCancel    = route{"POST", "/api/experimental/scans/{id}/cancel"}
	rScanEvents    = route{"GET", "/api/experimental/scans/{id}/events"}
	rScanAuto      = route{"PUT", "/api/experimental/scans/projects/{id}/auto-scan"}
	rScanRootAdd   = route{"POST", "/api/experimental/scans/roots"}
	rScanRootDel   = route{"DELETE", "/api/experimental/scans/roots"}
)

// pagesExtRoutes lists the routes of this file that are not in api/openapi.json.
var pagesExtRoutes = []route{rFindingStatus, rBOMAI, rBOMCloud, rScanEnqueue, rScanProject, rScanCancel, rScanEvents, rScanAuto, rScanRootAdd, rScanRootDel}

func init() { experimentalRoutes = append(experimentalRoutes, pagesExtRoutes...) }

// Finding statuses the Core accepts (Requirement 21.125).
var FindingStatuses = []string{"open", "in_progress", "resolved", "ignored", "accepted_risk", "completed"}

// SetFindingStatus changes the status of a finding and returns the finding the
// Core answers with, so the page shows the stored status (Requirement 21.125).
// reason and until are sent only when set; the Core accepts them for every
// status.
func (c *Client) SetFindingStatus(ctx context.Context, id, status, reason string) (Finding, error) {
	body := struct {
		Status string `json:"status"`
		Reason string `json:"reason,omitempty"`
	}{status, reason}
	var out Finding
	err := c.call(ctx, rFindingStatus, []string{id}, nil, body, &out)
	return out, err
}

// BOMComponent is one component of an AI-BOM or Cloud-BOM.
type BOMComponent struct {
	Type       string            `json:"type"`
	Name       string            `json:"name"`
	Version    string            `json:"version,omitempty"`
	Licenses   []string          `json:"licenses,omitempty"`
	Locations  []string          `json:"locations,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
}

// BOMGap names a provider whose data is missing from a BOM.
type BOMGap struct {
	Provider string `json:"provider"`
	Cause    string `json:"cause"`
}

// BOMFinding is a misconfiguration the BOM reports for one component. The Core
// writes the field names with a capital first letter; decoding ignores case.
type BOMFinding struct {
	ID        string `json:"id"`
	Rule      string `json:"rule"`
	Severity  string `json:"severity"`
	Component string `json:"component"`
	Version   string `json:"version"`
	Message   string `json:"message"`
}

// BOMDocument is the AI-BOM or Cloud-BOM.
type BOMDocument struct {
	Kind       string         `json:"kind"`
	Components []BOMComponent `json:"components"`
	Incomplete []BOMGap       `json:"incomplete"`
	Findings   []BOMFinding   `json:"findings"`
}

// BOMDoc reads the AI-BOM (kind "ai") or Cloud-BOM (kind "cloud"). A Core that
// does not serve the route answers 404; see IsNotFound.
func (c *Client) BOMDoc(ctx context.Context, kind string) (BOMDocument, error) {
	r := rBOMAI
	if kind == "cloud" {
		r = rBOMCloud
	}
	var out BOMDocument
	err := c.call(ctx, r, nil, nil, nil, &out)
	return out, err
}

// ScanRequest is the body of a scan job: the scanner kind and its target.
type ScanRequest struct {
	Kind       string `json:"kind"`
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
}

// StartScan queues a scan job (POST /api/experimental/scans) and returns the
// job the Core accepted (Requirement 21.133).
func (c *Client) StartScan(ctx context.Context, in ScanRequest) (ScanJob, error) {
	var out ScanJob
	err := c.call(ctx, rScanEnqueue, nil, nil, in, &out)
	return out, err
}

// ProjectScan is the answer of a project scan start: the scan id the progress
// stream is read with, or Skipped when nothing changed since the last scan.
type ProjectScan struct {
	ScanID    string `json:"scanId"`
	Directory string `json:"directory"`
	Skipped   bool   `json:"skipped"`
}

// StartProjectScan scans one project directory with bellu-scan, as the
// Web_App's Scan now does. force scans even when nothing changed.
// engines names the bellu-scan engines to run; none runs every engine.
func (c *Client) StartProjectScan(ctx context.Context, directory string, force bool, engines ...string) (ProjectScan, error) {
	body := struct {
		Directory string   `json:"directory"`
		Force     bool     `json:"force,omitempty"`
		Engines   []string `json:"engines,omitempty"`
	}{directory, force, engines}
	var out ProjectScan
	err := c.call(ctx, rScanProject, nil, nil, body, &out)
	return out, err
}

// CancelScan cancels a queued or running scan job and returns the job
// (Requirement 21.133).
func (c *Client) CancelScan(ctx context.Context, id string) (ScanJob, error) {
	var out ScanJob
	err := c.call(ctx, rScanCancel, []string{id}, nil, nil, &out)
	return out, err
}

// SetAutoScan turns the automatic scan of a project root on or off and returns
// the root the Core stored (Requirement 21.134).
func (c *Client) SetAutoScan(ctx context.Context, path string, on bool) (ScanRoot, error) {
	var out ScanRoot
	err := c.call(ctx, rScanAuto, []string{path}, nil, map[string]bool{"autoScan": on}, &out)
	return out, err
}

// AddScanRoot adds a project directory to the scan roots (Requirement 21.135).
func (c *Client) AddScanRoot(ctx context.Context, path string) (ScanRoot, error) {
	var out ScanRoot
	err := c.call(ctx, rScanRootAdd, nil, nil, map[string]string{"path": path}, &out)
	return out, err
}

// RemoveScanRoot removes a scan root; findings it produced stay.
func (c *Client) RemoveScanRoot(ctx context.Context, path string) error {
	return c.call(ctx, rScanRootDel, nil, query("path", path), nil, nil)
}

// ScanEvent is one line of a scan's event log.
type ScanEvent struct {
	Seq     uint64 `json:"seq"`
	Kind    string `json:"kind"`
	Engine  string `json:"engine,omitempty"`
	File    string `json:"file,omitempty"`
	Status  string `json:"status,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// ScanProgress is what one read of a scan's event stream returned.
type ScanProgress struct {
	// Percent is the last progress value, -1 when the stream sent none.
	Percent int
	Events  []ScanEvent
	// Done is true when the stream ended with its `done` message; Status is the
	// final status then.
	Done   bool
	Status string
	// LastSeq is the sequence of the newest event; pass it as after to continue.
	LastSeq uint64
}

// ScanEvents reads GET /api/experimental/scans/{id}/events for at most window
// and returns what arrived. Events with a sequence up to after are skipped by
// the Core (Last-Event-ID). The read ends at the `done` message, at the end of
// the stream or when the window passes; it is not an error when the window
// passes (Requirement 21.133).
func (c *Client) ScanEvents(ctx context.Context, id string, after uint64, window time.Duration) (ScanProgress, error) {
	out := ScanProgress{Percent: -1, LastSeq: after}
	rctx, cancel := context.WithTimeout(ctx, window)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, rScanEvents.method, c.endpoint(rScanEvents.expand(id), nil), nil)
	if err != nil {
		return out, &transportError{msg: "api: build request: " + c.scrub(errText(err))}
	}
	req.Header.Set("Accept", "text/event-stream")
	if after > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatUint(after, 10))
	}
	c.setAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		if rctx.Err() != nil && ctx.Err() == nil {
			return out, nil // the window passed before the answer came
		}
		return out, c.transport(rScanEvents, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		ae := decodeAPIError(resp)
		ae.Method, ae.Path = rScanEvents.method, rScanEvents.tmpl
		return out, ae
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var name, data string
	flush := func() {
		defer func() { name, data = "", "" }()
		if name == "" || data == "" {
			return
		}
		switch name {
		case "progress":
			var p struct {
				Percent int `json:"percent"`
			}
			if json.Unmarshal([]byte(data), &p) == nil {
				out.Percent = p.Percent
			}
		case "event":
			var e ScanEvent
			if json.Unmarshal([]byte(data), &e) == nil {
				out.Events = append(out.Events, e)
				if e.Seq > out.LastSeq {
					out.LastSeq = e.Seq
				}
			}
		case "done":
			var d struct {
				Status string `json:"status"`
			}
			_ = json.Unmarshal([]byte(data), &d)
			out.Done, out.Status = true, d.Status
		}
	}
	for sc.Scan() && !out.Done {
		line := sc.Text()
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
	flush()
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) && rctx.Err() == nil {
		return out, c.transport(rScanEvents, err)
	}
	return out, nil
}

// RequestLine names the failed request of err as `METHOD path status`, for
// the failed-request line of pages, panels and toasts (Requirement 21.137).
// The path is the route template, so it holds no id and no credential. It
// returns "" for an error that carries no request.
func RequestLine(err error) string {
	var ae *APIError
	if errors.As(err, &ae) && ae.Method != "" {
		return fmt.Sprintf("%s %s %d", ae.Method, ae.Path, ae.Status)
	}
	var te *transportError
	if errors.As(err, &te) && te.method != "" {
		return te.method + " " + te.path + " no answer"
	}
	return ""
}
