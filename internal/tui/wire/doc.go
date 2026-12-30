// Package wire declares the JSON shapes the terminal UI reads from the Core
// API (see .kiro/specs/bellu-code-tui).
//
// internal/core/httpapi/contract declares operations only and carries no body
// types, so every body and event payload used by the terminal UI is declared
// here, following api/openapi.json and internal/core/event/types.go. Event type
// names come from internal/core/event.
//
// Decoding rules: unknown JSON fields are ignored (encoding/json default; no
// decoder here calls DisallowUnknownFields), and a part of an unknown type is
// kept whole in Part.Raw so a generic row can show its type name.
//
// Paging: GET /api/session/{id}/message takes only include_reverted. It
// returns the whole ordered list ({"data": [...]}), so there is no cursor.
// Part order is the part's Ordinal.
package wire
