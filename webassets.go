//go:build !bundle

package buildinfo

import "io/fs"

// WebAssets returns the interface built into this program. Builds without the
// bundle tag carry none and read the web directory from disk.
func WebAssets() fs.FS { return nil }
