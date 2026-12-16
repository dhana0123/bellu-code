// Package catalogdata embeds the bundled Model_Catalog snapshot.
package catalogdata

import _ "embed"

// Snapshot is the content of models.json.
//
//go:embed models.json
var Snapshot []byte
