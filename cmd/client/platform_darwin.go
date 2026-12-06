//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
void tmPrepareWindow(void *window, int width, int height);
void tmAlert(const char *title, const char *text);
*/
import "C"

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"unsafe"

	webview "github.com/webview/webview_go"
)

// The window is WKWebView, the Safari engine built into macOS. It loads the
// service at 127.0.0.1 exactly like a browser tab, so sign-in cookies and
// same-origin checks are unchanged. webview_go keeps the main goroutine on
// the main thread, which AppKit requires.

var windowBusy func() bool

// The window as other goroutines see it, for closeWindow.
var (
	activeMu      sync.Mutex
	active        webview.WebView
	quitRequested bool
)

// closeWindow closes the window without asking, from any goroutine;
// webview_terminate is safe to call from another thread.
func closeWindow() {
	activeMu.Lock()
	defer activeMu.Unlock()
	quitRequested = true
	if active != nil {
		active.Terminate()
	}
}

// tmClientBusy tells the window whether quitting would stop answer jobs.
//
//export tmClientBusy
func tmClientBusy() C.int {
	if windowBusy != nil && windowBusy() {
		return 1
	}
	return 0
}

func showWindow(address string, busy func() bool) error {
	windowBusy = busy
	w := webview.New(false)
	defer w.Destroy()
	w.SetTitle(appTitle)
	// HintNone makes the window closable and resizable; the native side then
	// fits it to the screen and adds the menus.
	w.SetSize(windowWidth, windowHeight, webview.HintNone)
	w.SetSize(minWidth, minHeight, webview.HintMin)
	C.tmPrepareWindow(w.Window(), C.int(windowWidth), C.int(windowHeight))
	w.Navigate(address)
	activeMu.Lock()
	active = w
	quit := quitRequested
	activeMu.Unlock()
	if !quit {
		w.Run()
	}
	activeMu.Lock()
	active = nil
	activeMu.Unlock()
	return nil
}

func noWindowNote(error) string { return "独立窗口打不开，所以改用浏览器打开。\n\n" }

// waitForQuit keeps the service running while the browser shows it.
func waitForQuit(ctx context.Context, address string, _ func() bool, note string) {
	fmt.Printf("%s头歌妈妈已在浏览器中打开：%s\n按 Control+C 退出。\n", note, address)
	<-ctx.Done()
}

// focusWindow is not needed: macOS brings the running app forward instead of
// launching it twice.
func focusWindow() bool { return false }

// openURL shows a page in the default browser. Callers pass only the local
// service's address or an https link checked by the local API.
func openURL(address string) error { return exec.Command("open", address).Start() }

func alert(title, text string) {
	cTitle, cText := C.CString(title), C.CString(text)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cText))
	C.tmAlert(cTitle, cText)
}
