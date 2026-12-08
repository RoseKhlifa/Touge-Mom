//go:build bundle

package buildinfo

import (
	"embed"
	"io/fs"
)

// The packaged desktop client carries its interface: build web/ first
// (npm run build); the package scripts in desktop/build build the client
// with -tags bundle.
//
//go:embed web/index.html web/styles.css web/assets/brand-logo.png web/dist/*.js web/fonts
var bundledWeb embed.FS

// WebAssets returns the interface built into this program, laid out like the
// web directory.
func WebAssets() fs.FS {
	web, err := fs.Sub(bundledWeb, "web")
	if err != nil {
		panic(err)
	}
	return web
}
