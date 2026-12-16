// Package bskgschema declares the kinds and relation types that the BSKG
// cache owns: CVE and advisory entities fetched from BSKG, and one lookup
// entity per package that records when and how the lookup went. It imports
// only the standard library and schema.
package bskgschema

import "github.com/dhana0123/bellu-code/internal/graph/schema"

// SourceBSKG is the source name of the BSKG cache.
const SourceBSKG schema.Source = "bskg"

// CatBSKG is the collection category of the BSKG cache.
const CatBSKG = "bskg"

// Kind names.
const (
	KindCVE      = "cve"
	KindAdvisory = "advisory"
	KindLookup   = "bskg_lookup"
)

// Relation type names.
const (
	RelHasVulnerability = "has_vulnerability"
	RelLookedUp         = "looked_up"
)

// Declaration returns the BSKG cache source declaration.
func Declaration() schema.SourceDeclaration {
	pkgs := []string{"package", "dependency"}
	return schema.SourceDeclaration{
		Source: SourceBSKG,
		Kinds: []schema.KindDeclaration{
			{Name: KindCVE, Identity: []string{"id"}, Overview: schema.OvVuln, Description: "A CVE that BSKG reports for a package, identified by its CVE id. Source and fetch time are descriptive attributes."},
			{Name: KindAdvisory, Identity: []string{"id"}, Overview: schema.OvVuln, Description: "A security advisory that BSKG reports for a package, identified by its advisory id."},
			{Name: KindLookup, Identity: []string{"purl"}, Overview: schema.OvVuln, Description: "The record of a BSKG lookup for one package, identified by its versionless package URL. It holds the lookup status and fetch time."},
		},
		Categories: []schema.CategoryDeclaration{
			{ID: CatBSKG, Name: "BSKG vulnerability cache", Status: schema.Implemented},
		},
		Relations: []schema.RelationDeclaration{
			{Name: RelHasVulnerability, Direction: schema.Reverse, Confidence: schema.Extracted, Category: CatBSKG,
				Description: "The package or dependency has the CVE or advisory, so failure of the vulnerability impacts it.",
				From:        pkgs, To: []string{KindCVE, KindAdvisory}},
			{Name: RelLookedUp, Direction: schema.Forward, Confidence: schema.Extracted, Category: CatBSKG,
				Description: "The package or dependency was looked up in BSKG, and the lookup entity records the outcome.",
				From:        pkgs, To: []string{KindLookup}},
		},
	}
}
