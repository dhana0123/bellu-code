//go:build embedweb

package webui

import (
	"embed"
	"io/fs"
)

// dist holds the app build. `make web-embed` copies web/packages/app/dist to
// internal/webui/dist (git-ignored); `make release` then builds with -tags embedweb.
//
//go:embed all:dist
var dist embed.FS

func embeddedFS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
