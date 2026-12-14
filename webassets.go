//go:build !bundle

package buildinfo

import "io/fs"

// WebAssets returns the interface built into this program. Builds without the
// bundle tag carry none and read it from disk (desktop -web, or ui/dist).
func WebAssets() fs.FS { return nil }
