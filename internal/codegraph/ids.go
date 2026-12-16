package codegraph

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

// symbolIDPrefix is the class part of a stable symbol id, in the
// bid:<class>:<digest> form of cce.StableID.
const symbolIDPrefix = "bid:sym:"

// symbolIDDigestLen is the number of base32 characters kept from the digest.
const symbolIDDigestLen = 26

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// SymbolBID returns the stable id of a symbol. It depends only on the
// repository id, the file path relative to the repository root, the symbol
// kind and the qualified name (Requirement 14.7), so changing, adding or
// removing another file, or moving the symbol within its file, leaves it
// unchanged.
func SymbolBID(repoID, relPath, kind, qualified string) string {
	h := sha256.New()
	for i, f := range []string{repoID, normPath(relPath), kind, qualified} {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(f))
	}
	d := strings.ToLower(b32.EncodeToString(h.Sum(nil)))
	return symbolIDPrefix + d[:symbolIDDigestLen]
}

func normPath(p string) string { return strings.ReplaceAll(p, "\\", "/") }
