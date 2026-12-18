package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/plugin"
)

// Plugins lists the declared plugins; *plugin.Manager satisfies it.
type Plugins interface {
	Statuses() []plugin.Status
}

func init() {
	declare(contract.Op{ID: "plugin.list", Method: "GET", Path: "/api/plugin",
		Response: map[int]any{200: DataList[plugin.Status]{}}})
}

func (c *Core) pluginList(w http.ResponseWriter, _ *http.Request) error {
	items := []plugin.Status{}
	if c.d.Plugins != nil {
		items = c.d.Plugins.Statuses()
	}
	return ok(w, http.StatusOK, list(items))
}
