package httpapi

import (
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// ModelEntry is one model of GET /api/model. Prices are USD per million tokens.
type ModelEntry struct {
	ProviderID   string             `json:"provider_id"`
	ModelID      string             `json:"model_id"`
	Name         string             `json:"name"`
	ContextLimit int                `json:"context_limit"`
	OutputLimit  int                `json:"output_limit"`
	InputPrice   float64            `json:"input_price"`
	OutputPrice  float64            `json:"output_price"`
	ToolCall     bool               `json:"tool_call"`
	Reasoning    bool               `json:"reasoning"`
	Attachments  bool               `json:"attachments"`
	PriceTiers   []catalog.CostTier `json:"price_tiers,omitempty" jsonschema:"Context-size price overrides in USD per million tokens; omitted fields keep the base price"`
	Efforts      []string           `json:"efforts" jsonschema:"Reasoning efforts the model accepts, in order. Empty when the model has no reasoning"`
}

// ModelListQuery filters GET /api/model.
type ModelListQuery struct {
	Provider string `json:"provider,omitempty" jsonschema:"Only models of this provider id"`
}

// DefaultModel is the response of GET /api/model/default.
type DefaultModel struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Name       string `json:"name"`
	Source     string `json:"source" jsonschema:"config (the configured model) or fallback (the newest usable model)"`
}

func init() {
	declare(contract.Op{ID: "model.list", Method: "GET", Path: "/api/model", Query: ModelListQuery{},
		Response: map[int]any{200: DataList[ModelEntry]{}}, Errors: []int{400}},
		contract.Op{ID: "model.default", Method: "GET", Path: "/api/model/default",
			Response: map[int]any{200: DefaultModel{}}, Errors: []int{404}})
}

// modelDefault serves the Default_Model, or 404 no_usable_provider.
func (c *Core) modelDefault(w http.ResponseWriter, r *http.Request) error {
	ch, err := c.resolver().Default()
	if err != nil {
		if errors.Is(err, modelpick.ErrNoModel) {
			return notFoundReason("no_usable_provider", err.Error())
		}
		return err
	}
	return ok(w, http.StatusOK, DefaultModel{ProviderID: ch.ProviderID, ModelID: ch.ModelID, Name: ch.Name, Source: string(ch.Source)})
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
	res := c.resolver()
	for _, m := range c.models(c.cfg()) {
		if m.Disabled || (q.Provider != "" && m.ProviderID != q.Provider) {
			continue
		}
		out = append(out, ModelEntry{
			ProviderID: m.ProviderID, ModelID: m.ID, Name: m.Name,
			ContextLimit: m.Limit.Context, OutputLimit: m.Limit.Output,
			InputPrice: m.Cost.Input, OutputPrice: m.Cost.Output, PriceTiers: m.Cost.Tiers,
			ToolCall: m.Capabilities.Tools, Reasoning: m.Capabilities.Reasoning,
			Attachments: m.Capabilities.Attachment,
			Efforts:     effortNames(res.Efforts(m.ProviderID, m.ID)),
		})
	}
	return ok(w, http.StatusOK, list(out))
}

// effortNames converts an effort list to its wire strings; never nil.
func effortNames(in []provider.Effort) []string {
	out := make([]string, 0, len(in))
	for _, e := range in {
		out = append(out, string(e))
	}
	return out
}
