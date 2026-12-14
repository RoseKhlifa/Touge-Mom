//go:build production

package main

// packaged: packages look for updates (updates.go).
const packaged = true

// browserArgs is empty in packages: nothing may attach to the window's page.
func browserArgs() []string { return nil }

// devJobs: packages never pretend.
func devJobs() int { return 0 }
