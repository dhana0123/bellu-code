package scans

import (
	"context"
	"errors"
	"net/http"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
)

// ProjectSubmitter starts, joins or skips the scan of a project directory
// (belluscan.Projects).
type ProjectSubmitter interface {
	Submit(ctx context.Context, dir string, force bool) (belluscan.Submission, error)
}

type projectBody struct {
	Directory *string `json:"directory"`
	Force     bool    `json:"force"`
}

type projectAccepted struct {
	ScanID    string `json:"scanId"`
	Directory string `json:"directory"`
}

type projectSkipped struct {
	Skipped bool `json:"skipped"`
}

// project handles POST /api/experimental/scans/projects (Requirement 33.1 to
// 33.9, 33.15). Authentication is applied by the route table (33.2) and the
// security_scanners flag by Mount (33.17).
func (h *handler) project(w http.ResponseWriter, r *http.Request) {
	var b projectBody
	if !decode(w, r, &b, `{"directory": "<absolute path>", "force": <boolean>}`) {
		return
	}
	if b.Directory == nil {
		invalid(w, "directory", "is required")
		return
	}
	if h.d.Projects == nil {
		conflict(w, "scanner_unavailable", "bellu-scan is not enabled")
		return
	}
	s, err := h.d.Projects.Submit(r.Context(), *b.Directory, b.Force)
	var bad *belluscan.InvalidDirectoryError
	switch {
	case errors.As(err, &bad):
		invalid(w, "directory", bad.Msg)
	case errors.Is(err, belluscan.ErrUnavailable):
		conflict(w, "scanner_unavailable", "bellu-scan is unavailable")
	case errors.Is(err, belluscan.ErrQueueFull):
		conflict(w, "queue_full", "the project scan queue is full")
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"_tag": "UnknownError", "message": "internal error"})
	case s.Skipped:
		writeJSON(w, http.StatusOK, projectSkipped{Skipped: true})
	default:
		writeJSON(w, http.StatusAccepted, projectAccepted{ScanID: s.ScanID, Directory: s.Root})
	}
}
