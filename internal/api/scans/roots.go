package scans

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

// RootService is the scan root store as the routes use it
// (belluscan.ScanRootStore).
type RootService interface {
	List() []belluscan.Root
	Add(ctx context.Context, path, source string) (belluscan.Root, bool, error)
	Remove(ctx context.Context, path string) (bool, error)
	SetAutoScan(ctx context.Context, path string, on bool) error
}

type wireEngine struct {
	Name            string `json:"name"`
	Status          string `json:"status"`
	Reason          string `json:"reason,omitempty"`
	DataSource      string `json:"dataSource,omitempty"`
	UnresolvedPurls uint64 `json:"unresolvedPurls,omitempty"`
}

// wireRoot is one scan root with its latest project scan (Req 34.1, 34.4,
// 34.5, 34.7).
type wireRoot struct {
	Path            string         `json:"path"`
	AssetID         string         `json:"assetId,omitempty"`
	Source          string         `json:"source"`
	AddedAt         string         `json:"addedAt"`
	Status          string         `json:"status"`
	Percent         *int           `json:"percent,omitempty"`
	AutoScan        bool           `json:"autoScan"`
	LastTriggeredAt string         `json:"lastTriggeredAt,omitempty"`
	ScanID          string         `json:"scanId,omitempty"`
	StartedAt       string         `json:"startedAt,omitempty"`
	EndedAt         string         `json:"endedAt,omitempty"`
	Error           string         `json:"error,omitempty"`
	ToolVersion     string         `json:"toolVersion,omitempty"`
	RulePackVersion string         `json:"rulePackVersion,omitempty"`
	DataSource      string         `json:"dataSource,omitempty"`
	UnresolvedPurls uint64         `json:"unresolvedPurls,omitempty"`
	Mode            string         `json:"mode,omitempty"`
	Partial         bool           `json:"partial,omitempty"`
	Engines         []wireEngine   `json:"engines"`
	Severity        map[string]int `json:"severity"`
	Warnings        []string       `json:"warnings"`
}

type rootPage struct {
	Items     []wireRoot `json:"items"`
	Available bool       `json:"available"`
}

func toWireRoot(r belluscan.Root) wireRoot {
	w := wireRoot{Path: r.Path, Source: r.Source, AddedAt: ts(r.AddedAt), Status: r.Status, Percent: r.Percent, AutoScan: r.AutoScan, ScanID: r.ScanID,
		Error: r.Error, Engines: []wireEngine{}, Severity: map[string]int{}, Warnings: []string{}}
	// The repository entity id the findings of this root carry, so a client can filter findings by project.
	if id, err := belluscan.TargetID(r.Path); err == nil {
		w.AssetID = id
	}
	if r.StartedAt != nil {
		w.StartedAt = ts(*r.StartedAt)
	}
	if r.LastTriggeredAt != nil {
		w.LastTriggeredAt = ts(*r.LastTriggeredAt)
	}
	if r.EndedAt != nil {
		w.EndedAt = ts(*r.EndedAt)
	}
	var sum belluscan.RunSummary
	if len(r.Report) > 0 && json.Unmarshal(r.Report, &sum) == nil {
		w.ToolVersion, w.RulePackVersion = sum.ToolVersion, sum.RulePackVersion
		w.DataSource, w.UnresolvedPurls = sum.DataSource, sum.UnresolvedPurls
		w.Mode, w.Partial = sum.Mode, sum.Partial
		for _, e := range sum.Engines {
			w.Engines = append(w.Engines, wireEngine{Name: e.Name, Status: e.Status, Reason: e.Reason,
				DataSource: e.DataSource, UnresolvedPurls: e.UnresolvedPurls})
		}
		for k, v := range sum.Severity {
			w.Severity[k] = v
		}
		w.Warnings = append(w.Warnings, sum.Warnings...)
	}
	return w
}

// roots handles GET /api/experimental/scans/projects. available is false
// while bellu-scan cannot run, so the page can disable Scan now (Req 34.6).
func (h *handler) roots(w http.ResponseWriter, _ *http.Request) {
	out := rootPage{Items: []wireRoot{}, Available: h.d.Projects != nil}
	if h.d.Roots != nil {
		for _, r := range h.d.Roots.List() {
			out.Items = append(out.Items, toWireRoot(r))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type rootBody struct {
	Path *string `json:"path"`
}

// addRoot handles POST /api/experimental/scans/roots. It validates the
// directory like the project scan route and does not start a scan.
func (h *handler) addRoot(w http.ResponseWriter, r *http.Request) {
	var b rootBody
	if !decode(w, r, &b, `{"path": "<absolute path>"}`) {
		return
	}
	if b.Path == nil {
		invalid(w, "path", "is required")
		return
	}
	if h.d.Roots == nil {
		conflict(w, "scanner_unavailable", "bellu-scan is not enabled")
		return
	}
	dir, err := belluscan.ValidateDirectory(*b.Path)
	var bad *belluscan.InvalidDirectoryError
	if errors.As(err, &bad) {
		invalid(w, "path", bad.Msg)
		return
	}
	root, _, err := h.d.Roots.Add(r.Context(), dir, belluscan.SourceUser)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"_tag": "UnknownError", "message": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, toWireRoot(root))
}

// removeRoot handles DELETE /api/experimental/scans/roots?path=. Stored
// findings stay (Req 34.8).
func (h *handler) removeRoot(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		invalid(w, "path", "is required")
		return
	}
	if h.d.Roots == nil {
		conflict(w, "scanner_unavailable", "bellu-scan is not enabled")
		return
	}
	ok, err := h.d.Roots.Remove(r.Context(), p)
	switch {
	case errors.Is(err, belluscan.ErrEnvRoot):
		conflict(w, "root_from_environment", "this root comes from the environment and cannot be removed")
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"_tag": "UnknownError", "message": "internal error"})
	case !ok:
		notFound(w, "scan root not found")
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
	}
}
