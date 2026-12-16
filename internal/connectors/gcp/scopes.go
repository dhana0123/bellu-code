package gcp

import (
	"context"

	"github.com/dhana0123/bellu-code/internal/connectors/lifecycle"
)

// ProjectIDs lists the active projects visible to the service account, for the scope step.
func (p *Provider) ProjectIDs(ctx context.Context, c lifecycle.Call) ([]string, error) {
	return p.projects(ctx, c)
}
