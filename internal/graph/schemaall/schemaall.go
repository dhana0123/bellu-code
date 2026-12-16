// Package schemaall lists every source declaration and holds the merged
// registry. Adding a source means adding its Declaration to Sources.
package schemaall

import (
	"sync"

	"github.com/dhana0123/bellu-code/internal/bskgschema"
	"github.com/dhana0123/bellu-code/internal/connectors/aws/awsschema"
	"github.com/dhana0123/bellu-code/internal/connectors/azure/azureschema"
	"github.com/dhana0123/bellu-code/internal/connectors/gcp/gcpschema"
	"github.com/dhana0123/bellu-code/internal/connectors/kubernetes/k8sschema"
	"github.com/dhana0123/bellu-code/internal/correlate/corrschema"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
	"github.com/dhana0123/bellu-code/internal/graph/schema/aischema"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
	"github.com/dhana0123/bellu-code/internal/graph/schema/coreschema"
	"github.com/dhana0123/bellu-code/internal/posture/postureschema"
)

// Sources returns the declaration of every source.
func Sources() []schema.SourceDeclaration {
	return []schema.SourceDeclaration{
		coreschema.Declaration(),
		awsschema.Declaration(),
		corrschema.Declaration(),
		codeschema.Declaration(),
		postureschema.Declaration(),
		gcpschema.Declaration(),
		azureschema.Declaration(),
		k8sschema.Declaration(),
		aischema.Declaration(),
		bskgschema.Declaration(),
	}
}

var (
	once sync.Once
	reg  *schema.Registry
	err  error
)

// Default merges Sources once and returns the registry, or the merge error.
func Default() (*schema.Registry, error) {
	once.Do(func() {
		reg, err = schema.MergeRequired(map[schema.Source]schema.Requirement{schema.SourceAWS: awsschema.Required}, Sources()...)
	})
	return reg, err
}
