//go:build bundle

package buildinfo

import (
	"embed"
	"io/fs"
)

// The packaged desktop client carries its interface, the client's own
// (ui/): build it first (npm run ui:build); the package scripts in
// desktop/build build the client with -tags bundle. all: keeps the Vite
// manifest in ui/dist/.vite, which marks the build.
//
//go:embed all:ui/dist
var bundledUI embed.FS

// WebAssets returns the interface built into this program, laid out like
// ui/dist.
func WebAssets() fs.FS {
	ui, err := fs.Sub(bundledUI, "ui/dist")
	if err != nil {
		panic(err)
	}
	return ui
}
