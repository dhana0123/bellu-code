//go:build belluscan_embed

package sandbox

import (
	_ "embed"
	"strings"
)

// The release build copies the binary and its digest here (both git-ignored).

//go:embed embedded/bellu-scan
var embeddedBin []byte

//go:embed embedded/bellu-scan.sha256
var embeddedSum string

func embeddedBinary() ([]byte, string, bool) {
	s := strings.Fields(embeddedSum)
	if len(embeddedBin) == 0 || len(s) == 0 {
		return nil, "", false
	}
	return embeddedBin, s[0], true
}
