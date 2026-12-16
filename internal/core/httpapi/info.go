package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// Links are the console and account targets from Bellu_Config. A link whose
// endpoint is unset or invalid is left out.
type Links struct {
	Console string `json:"console,omitempty"`
	Account string `json:"account,omitempty"`
}

// Info is the payload of GET /api/info.
type Info struct {
	Version string `json:"version"`
	Links   Links  `json:"links"`
	// Notices name the setting behind each missing link.
	Notices []string `json:"notices"`
}

func init() {
	declare(contract.Op{ID: "info.get", Method: "GET", Path: "/api/info", Public: true,
		Response: map[int]any{200: Info{}}})
}

func (c *Core) infoGet(w http.ResponseWriter, r *http.Request) error {
	cfg := c.cfg()
	out := Info{Version: c.d.Version, Notices: []string{}}
	for _, l := range []struct {
		name string
		dst  *string
	}{{config.EndpointConsole, &out.Links.Console}, {config.EndpointAccount, &out.Links.Account}} {
		v, st := config.EndpointFrom(cfg, l.name)
		if st == config.StatusOK {
			*l.dst = v
			continue
		}
		out.Notices = append(out.Notices, config.DisabledMessage(l.name, l.name+" link", st))
	}
	return ok(w, http.StatusOK, out)
}
