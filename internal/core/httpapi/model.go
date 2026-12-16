package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// ModelEntry is one model of GET /api/model. Prices are USD per million tokens.
type ModelEntry struct {
	ProviderID   string  `json:"provider_id"`
	ModelID      string  `json:"model_id"`
	Name         string  `json:"name"`
	ContextLimit int     `json:"context_limit"`
	OutputLimit  int     `json:"output_limit"`
	InputPrice   float64 `json:"input_price"`
	OutputPrice  float64 `json:"output_price"`
	ToolCall     bool    `json:"tool_call"`
	Reasoning    bool    `json:"reasoning"`
	Attachments  bool    `json:"attachments"`
}

// ModelListQuery filters GET /api/model.
type ModelListQuery struct {
	Provider string `json:"provider,omitempty" jsonschema:"Only models of this provider id"`
}

func init() {
	declare(contract.Op{ID: "model.list", Method: "GET", Path: "/api/model", Query: ModelListQuery{},
		Response: map[int]any{200: DataList[ModelEntry]{}}, Errors: []int{400}})
}

// models returns the merged catalog: catalog entries with the config
// overrides applied, config values first.
func (c *Core) models(cfg config.Config) []catalog.Model {
	if c.d.Catalog == nil {
		return catalog.Merge(catalog.Snapshot{}, cfg.Providers)
	}
	return c.d.Catalog.Models(cfg.Providers)
}

func (c *Core) modelList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[ModelListQuery](r)
	if err != nil {
		return err
	}
	out := []ModelEntry{}
	for _, m := range c.models(c.cfg()) {
		if m.Disabled || (q.Provider != "" && m.ProviderID != q.Provider) {
			continue
		}
		out = append(out, ModelEntry{
			ProviderID: m.ProviderID, ModelID: m.ID, Name: m.Name,
			ContextLimit: m.Limit.Context, OutputLimit: m.Limit.Output,
			InputPrice: m.Cost.Input, OutputPrice: m.Cost.Output,
			ToolCall: m.Capabilities.Tools, Reasoning: m.Capabilities.Reasoning,
			Attachments: m.Capabilities.Attachment,
		})
	}
	return ok(w, http.StatusOK, list(out))
}
