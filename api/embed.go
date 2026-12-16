// Package api embeds the committed API_Contract so the server can serve it.
// The file is written by `go run ./tools/openapigen`.
package api

import _ "embed"

// OpenAPI is the bytes of openapi.json.
//
//go:embed openapi.json
var OpenAPI []byte
