package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// exit ends the program once it has shut down in order: the service closed,
// the jobs recorded and the log written. On Windows the process ends at once,
// without the calls Windows makes into the libraries while a process exits.
// The notification library under Wails' notifications (go-toast) leaves its
// COM class object, written in Go, registered to the end; Windows then calls
// it while the process exits, when Go can no longer take calls, so quitting
// crashed and could leave the process hanging, holding the single-instance
// lock that keeps the program from starting again.
func exit(code int) {
	_ = windows.TerminateProcess(windows.CurrentProcess(), uint32(code))
	os.Exit(code)
}
