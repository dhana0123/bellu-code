package provider

import (
	"context"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
)

// ModelLister is implemented by providers that can ask their server which
// models it serves. Limits the server does not report are 0 (unknown).
type ModelLister interface {
	ListModels(ctx context.Context) ([]catalog.Model, error)
}
