//go:build !windows && !(darwin && cgo)

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

// Other systems have no window yet, and a macOS build without cgo cannot
// make one: the client shows the service in the default browser.

func showWindow(string, func() bool) error { return errNoWindow }

func noWindowNote(error) string { return "" }

// waitForQuit keeps the service running while the browser shows it.
func waitForQuit(ctx context.Context, address string, _ func() bool, note string) {
	fmt.Printf("%s头歌妈妈已在浏览器中打开：%s\n按 Ctrl+C 退出。\n", note, address)
	<-ctx.Done()
}

func focusWindow() bool { return false }

func closeWindow() {}

// openURL shows a page in the default browser. Callers pass only the local
// service's address or an https link checked by the local API.
func openURL(address string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", address).Start()
	}
	return exec.Command("xdg-open", address).Start()
}

// alert reports a startup failure; it was already printed.
func alert(string, string) {}
