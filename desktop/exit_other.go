//go:build !windows

package main

import "os"

// exit ends the program once it has shut down in order (see exit_windows.go).
func exit(code int) { os.Exit(code) }
