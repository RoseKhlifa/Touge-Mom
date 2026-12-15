//go:build !windows && !darwin

package update

import "net/url"

// osProxy: elsewhere the environment's proxy settings are all there is.
func osProxy(*url.URL) *url.URL { return nil }
