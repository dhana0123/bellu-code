// Package schema embeds the published JSON schemas so Go code can validate
// documents against the same files that are shipped to editors.
package schema

import _ "embed"

// Config is schema/config.schema.json.
//
//go:embed config.schema.json
var Config []byte
