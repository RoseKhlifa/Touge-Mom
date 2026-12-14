//go:build !windows

package main

// noticesOff reports whether the computer keeps the program's notifications
// from showing. macOS asks the student itself the first time (see
// background.authorize), so the program need not say it.
func noticesOff() bool { return false }
