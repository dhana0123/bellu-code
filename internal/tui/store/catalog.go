package store

import "github.com/dhana0123/bellu-code/internal/tui/wire"

// CatalogLoaded replaces the provider and model catalog. The provider
// connection dialog sends it after a credential is stored or a login
// completes, so that the model list reflects the new provider (Requirement 11.6).
type CatalogLoaded struct {
	msg
	Providers []wire.ProviderEntry
	Models    []wire.ModelEntry
}
