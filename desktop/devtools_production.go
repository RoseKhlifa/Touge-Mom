//go:build production

package main

// browserArgs is empty in packages: nothing may attach to the window's page.
func browserArgs() []string { return nil }
