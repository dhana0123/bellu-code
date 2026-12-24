package agent

import (
	"context"
	"errors"

	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// ModelResolver resolves the model of a step. *modelpick.Resolver
// implements it.
type ModelResolver interface {
	Turn(sessionModel *session.ModelRef, agentModel string) (modelpick.Choice, error)
	Limits(providerID, modelID string) (contextLimit, outputLimit int)
	// Prices returns the catalog prices of a model; false when unknown.
	Prices(providerID, modelID string) (session.Prices, bool)
}

// ImageResolver is an optional ModelResolver extension that reports whether
// a model accepts image input. *modelpick.Resolver implements it; a resolver
// without it counts as not accepting images.
type ImageResolver interface {
	AcceptsImages(providerID, modelID string) bool
}

// ReasoningResolver is an optional ModelResolver extension that reports
// whether a model is reasoning capable. *modelpick.Resolver implements it; a
// resolver without it counts every model as not reasoning capable.
type ReasoningResolver interface {
	SupportsReasoning(providerID, modelID string) bool
}

// ModelInfoResolver is an optional ModelResolver extension that describes a
// model for the adapters. *modelpick.Resolver implements it; nil means the
// resolver cannot tell.
type ModelInfoResolver interface {
	Info(providerID, modelID string) *provider.ModelInfo
}

// TurnResolve returns a PromptInput.Resolve that reads the session's stored
// model before every step, so a model switch or a new provider key applies
// at the next step. agentModel is the agent's configured "provider/model".
func TurnResolve(res ModelResolver, store *session.Store, sessionID, agentModel string) func() (ResolvedModel, error) {
	return func() (ResolvedModel, error) {
		var stored *session.ModelRef
		if store != nil {
			s, err := store.GetSession(context.Background(), sessionID)
			if err != nil {
				return ResolvedModel{}, err
			}
			stored = s.Model
		}
		c, err := res.Turn(stored, agentModel)
		if err != nil {
			return ResolvedModel{}, ModelError(err)
		}
		cl, ol := res.Limits(c.ProviderID, c.ModelID)
		rm := ResolvedModel{Model: c.Ref(), ContextLimit: cl, OutputLimit: ol}
		if ir, ok := res.(ImageResolver); ok {
			rm.Images = ir.AcceptsImages(c.ProviderID, c.ModelID)
		}
		if rr, ok := res.(ReasoningResolver); ok {
			rm.Reasoning = rr.SupportsReasoning(c.ProviderID, c.ModelID)
		}
		if mr, ok := res.(ModelInfoResolver); ok {
			rm.Info = mr.Info(c.ProviderID, c.ModelID)
		}
		if p, ok := res.Prices(c.ProviderID, c.ModelID); ok {
			rm.Prices = &p
		}
		return rm, nil
	}
}

// ModelError converts a resolver error into the provider error published as
// session.error: kind no_model or model_unavailable.
func ModelError(err error) error {
	var un *modelpick.ErrUnavailable
	switch {
	case errors.As(err, &un):
		return provider.NewError(un.ProviderID, un.ModelID, 0, provider.KindModelUnavailable, un.Error())
	case errors.Is(err, modelpick.ErrNoModel):
		return provider.NewError("", "", 0, provider.KindNoModel, err.Error())
	}
	return err
}
