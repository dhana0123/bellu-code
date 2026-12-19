package httpapi

import (
	"context"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/plugin"
)

// ComposerStatusResult is the response of GET /api/session/{id}/composer-status.
type ComposerStatusResult struct {
	Items []plugin.StatusItem `json:"items" jsonschema:"Footer items of the plugins that answered within a second"`
}

func init() {
	declare(contract.Op{ID: "composer.status", Method: "GET", Path: "/api/session/{id}/composer-status",
		Response: map[int]any{200: ComposerStatusResult{}}, Errors: []int{404}})
}

// composerStatus returns the Composer footer items of the plugins, asked with
// the session id and its folder.
func (c *Core) composerStatus(w http.ResponseWriter, r *http.Request) error {
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	paths, err := c.resolveSessionRoot(sess)
	if err != nil {
		return err
	}
	items := []plugin.StatusItem{}
	if cs, has := c.d.Plugins.(interface {
		ComposerStatus(ctx context.Context, sessionID, dir string) []plugin.StatusItem
	}); has {
		if got := cs.ComposerStatus(r.Context(), sess.ID, paths.Root()); got != nil {
			items = got
		}
	}
	return ok(w, http.StatusOK, ComposerStatusResult{Items: items})
}
