//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// The window is a plain Win32 window hosting WebView2 (the Edge engine that
// ships with Windows 10 and 11). It loads the service at 127.0.0.1 exactly
// like a browser tab, so sign-in cookies and same-origin checks are
// unchanged.

const (
	windowClass = "TougeMomWindow"
	// The page's paper colour, shown while WebView2 starts.
	paperR, paperG, paperB = 0xf6, 0xef, 0xe2

	webView2Download = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
)

const (
	wmDestroy        = 0x0002
	wmMove           = 0x0003
	wmSize           = 0x0005
	wmActivate       = 0x0006
	wmClose          = 0x0010
	wmGetMinMaxInfo  = 0x0024
	wmMoving         = 0x0216
	wmDPIChanged     = 0x02E0
	wmAppQuit        = 0x8001 // WM_APP+1: close without asking
	waInactive       = 0
	wsOverlapped     = 0x00CF0000 // WS_OVERLAPPEDWINDOW
	csVRedraw        = 0x0001
	csHRedraw        = 0x0002
	swShowNormal     = 1
	swRestore        = 9
	imageIcon        = 1
	lrShared         = 0x8000
	idcArrow         = 32512
	idiApplication   = 32512
	smCxIcon         = 11
	smCyIcon         = 12
	smCxSmIcon       = 49
	smCySmIcon       = 50
	spiGetWorkArea   = 0x0030
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	mbOK             = 0x0000
	mbYesNo          = 0x0004
	mbIconError      = 0x0010
	mbIconWarning    = 0x0030
	mbIconInfo       = 0x0040
	mbDefButton2     = 0x0100
	mbSetForeground  = 0x10000
	idYes            = 6
	dpiPerMonitorV2  = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	cwUseDefault     = -0x80000000
	defaultScreenDPI = 96
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procUpdateWindow                  = user32.NewProc("UpdateWindow")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procIsIconic                      = user32.NewProc("IsIconic")
	procFindWindowW                   = user32.NewProc("FindWindowW")
	procLoadImageW                    = user32.NewProc("LoadImageW")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procSystemParametersInfoW         = user32.NewProc("SystemParametersInfoW")
	procGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetConsoleWindow              = kernel32.NewProc("GetConsoleWindow")
	procCreateSolidBrush              = gdi32.NewProc("CreateSolidBrush")
)

type point struct{ x, y int32 }

type rect struct{ left, top, right, bottom int32 }

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrackSize, maxTrackSize point
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   windows.Handle
	icon       windows.Handle
	cursor     windows.Handle
	background windows.Handle
	menuName   *uint16
	className  *uint16
	iconSm     windows.Handle
}

func init() {
	// Before any window or message box exists: draw crisply at the screen's
	// real scale instead of being stretched by Windows. Windows 10 1703+;
	// older systems keep the default.
	if procSetProcessDpiAwarenessContext.Find() == nil {
		_, _, _ = procSetProcessDpiAwarenessContext.Call(dpiPerMonitorV2)
	}
}

// nativeWindow is the one open window. All of it runs on the main thread:
// the edge package locks it and enters the COM apartment WebView2 needs.
type nativeWindow struct {
	hwnd     uintptr
	chromium *edge.Chromium
	busy     func() bool
}

var current *nativeWindow

// The window as other goroutines see it, for closeWindow.
var (
	windowHandle  atomic.Uintptr
	quitRequested atomic.Bool
)

// closeWindow closes the window without asking, from any goroutine.
func closeWindow() {
	quitRequested.Store(true)
	if hwnd := windowHandle.Load(); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
	}
}

func showWindow(address string, busy func() bool) error {
	if version, err := webviewloader.GetInstalledVersion(); err != nil || version == "" {
		return fmt.Errorf("%w: WebView2 runtime not found (%v)", errNoWebView2, err)
	}
	dataPath, err := webViewDataPath()
	if err != nil {
		return fmt.Errorf("%w: %v", errNoWindow, err)
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return fmt.Errorf("%w: %v", errNoWindow, err)
	}
	className, _ := windows.UTF16PtrFromString(windowClass)
	title, _ := windows.UTF16PtrFromString(appTitle)
	class := wndClassEx{
		style:      csHRedraw | csVRedraw,
		wndProc:    windows.NewCallback(wndProc),
		instance:   instance,
		icon:       loadIcon(instance, smCxIcon, smCyIcon),
		iconSm:     loadIcon(instance, smCxSmIcon, smCySmIcon),
		cursor:     loadCursor(),
		background: solidBrush(paperR, paperG, paperB),
		className:  className,
	}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return fmt.Errorf("%w: RegisterClassEx: %v", errNoWindow, err)
	}
	x, y, width, height := initialBounds()
	current = &nativeWindow{busy: busy}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)), wsOverlapped,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		current = nil
		return fmt.Errorf("%w: CreateWindowEx: %v", errNoWindow, err)
	}
	current.hwnd = hwnd
	_, _, _ = procShowWindow.Call(hwnd, swShowNormal)
	_, _, _ = procUpdateWindow.Call(hwnd)

	chromium := edge.NewChromium()
	chromium.DataPath = dataPath
	chromium.MessageCallback = func(string) {}
	chromium.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateAllow)
	if !chromium.Embed(hwnd) {
		// Without the window procedure, destroying the window posts no quit
		// message that would end the browser fallback's dialog at once.
		current = nil
		_, _, _ = procDestroyWindow.Call(hwnd)
		return fmt.Errorf("%w: WebView2 did not start", errNoWebView2)
	}
	current.chromium = chromium
	if settings, err := chromium.GetSettings(); err == nil {
		// Keep the right-click menu (paste a key), drop the developer tools.
		_ = settings.PutAreDevToolsEnabled(false)
	}
	if controller := chromium.GetController(); controller != nil {
		if second := controller.GetICoreWebView2Controller2(); second != nil {
			_ = second.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 255, R: paperR, G: paperG, B: paperB})
		}
	}
	chromium.Resize()
	chromium.Focus()
	chromium.Navigate(address)
	windowHandle.Store(hwnd)
	if quitRequested.Load() {
		_, _, _ = procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
	}

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 { // WM_QUIT or an error
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	windowHandle.Store(0)
	current = nil
	return nil
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if w := current; w != nil {
		switch msg {
		case wmSize:
			if w.chromium != nil {
				w.chromium.Resize()
			}
			return 0
		case wmMove, wmMoving:
			if w.chromium != nil {
				_ = w.chromium.NotifyParentWindowPositionChanged()
			}
		case wmActivate:
			if wParam&0xffff != waInactive && w.chromium != nil {
				w.chromium.Focus()
				return 0
			}
		case wmGetMinMaxInfo:
			dpi := windowDPI(hwnd)
			info := *(**minMaxInfo)(unsafe.Pointer(&lParam))
			info.minTrackSize = point{int32(minWidth * dpi / defaultScreenDPI), int32(minHeight * dpi / defaultScreenDPI)}
			return 0
		case wmDPIChanged:
			// Moved to a screen with another scale: take the size Windows suggests.
			r := *(**rect)(unsafe.Pointer(&lParam))
			_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), swpNoZOrder|swpNoActivate)
			return 0
		case wmClose:
			if w.busy != nil && w.busy() && !confirmQuit(hwnd) {
				return 0
			}
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		case wmAppQuit:
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

// errNoWebView2 is errNoWindow because the WebView2 runtime is missing or
// would not start.
var errNoWebView2 = fmt.Errorf("%w: WebView2", errNoWindow)

func noWindowNote(err error) string {
	if errors.Is(err, errNoWebView2) {
		return "这台电脑缺少 Microsoft Edge WebView2 组件，所以改用浏览器打开。安装后就能使用独立窗口：\n" + webView2Download + "\n\n"
	}
	return "独立窗口打不开，所以改用浏览器打开。\n\n"
}

// confirmQuit asks before quitting stops answer jobs. "No" is the default.
func confirmQuit(owner uintptr) bool {
	return messageBox(owner, "还有作业正在做。退出后这些作业会停止，已经完成的关卡不受影响。\n\n确定要退出头歌妈妈吗？", mbYesNo|mbIconWarning|mbDefButton2) == idYes
}

// waitForQuit keeps the service running while the browser shows it. A
// windowed program has no console to close, so a dialog stands in for it.
func waitForQuit(ctx context.Context, address string, busy func() bool, note string) {
	if hasConsole() {
		fmt.Printf("%s头歌妈妈已在浏览器中打开：%s\n按 Ctrl+C 退出。\n", note, address)
		<-ctx.Done()
		return
	}
	text := note + "头歌妈妈已在浏览器中打开：" + address + "\n\n使用期间请保留这个提示；点“确定”会退出头歌妈妈。"
	for {
		messageBox(0, text, mbOK|mbIconInfo|mbSetForeground)
		if !busy() || confirmQuit(0) {
			return
		}
	}
}

// focusWindow brings the window of the copy already running to the front.
func focusWindow() bool {
	className, _ := windows.UTF16PtrFromString(windowClass)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	return true
}

// openURL shows a page in the default browser. Callers pass only the local
// service's address or an https link checked by the local API.
func openURL(address string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

// alert reports a startup failure. A console run already printed it.
func alert(title, text string) {
	if hasConsole() {
		return
	}
	messageBoxTitled(0, text, title, mbOK|mbIconError|mbSetForeground)
}

func messageBox(owner uintptr, text string, flags uint32) int32 {
	return messageBoxTitled(owner, text, appTitle, flags)
}

func messageBoxTitled(owner uintptr, text, title string, flags uint32) int32 {
	textPtr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	titlePtr, _ := windows.UTF16PtrFromString(title)
	result, _ := windows.MessageBox(windows.HWND(owner), textPtr, titlePtr, flags)
	return result
}

func hasConsole() bool {
	r, _, _ := procGetConsoleWindow.Call()
	return r != 0
}

// webViewDataPath keeps WebView2's profile (cookies, cache) in the local
// application data folder, not next to the program, which may be read-only.
func webViewDataPath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "TougeMom", "WebView2")
	return dir, os.MkdirAll(dir, 0o700)
}

// initialBounds centres a window of the logical size on the primary screen's
// work area, at that screen's scale.
func initialBounds() (x, y, width, height int32) {
	dpi := int32(defaultScreenDPI)
	if procGetDpiForSystem.Find() == nil {
		if r, _, _ := procGetDpiForSystem.Call(); r != 0 {
			dpi = int32(r)
		}
	}
	var work rect
	if ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ok == 0 {
		return cwUseDefault, cwUseDefault, windowWidth * dpi / defaultScreenDPI, windowHeight * dpi / defaultScreenDPI
	}
	areaWidth, areaHeight := work.right-work.left, work.bottom-work.top
	width = min(windowWidth*dpi/defaultScreenDPI, areaWidth*92/100)
	height = min(windowHeight*dpi/defaultScreenDPI, areaHeight*92/100)
	return work.left + (areaWidth-width)/2, work.top + (areaHeight-height)/2, width, height
}

func windowDPI(hwnd uintptr) int32 {
	if procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(hwnd); r != 0 {
			return int32(r)
		}
	}
	return defaultScreenDPI
}

// loadIcon reads the program icon (resource 1, added by go-winres when the
// client is packaged); a source build shows the default icon.
func loadIcon(instance windows.Handle, widthMetric, heightMetric uintptr) windows.Handle {
	width, _, _ := procGetSystemMetrics.Call(widthMetric)
	height, _, _ := procGetSystemMetrics.Call(heightMetric)
	icon, _, _ := procLoadImageW.Call(uintptr(instance), 1, imageIcon, width, height, lrShared)
	if icon == 0 {
		icon, _, _ = procLoadImageW.Call(0, idiApplication, imageIcon, width, height, lrShared)
	}
	return windows.Handle(icon)
}

func loadCursor() windows.Handle {
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	return windows.Handle(cursor)
}

func solidBrush(r, g, b uint32) windows.Handle {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(r | g<<8 | b<<16))
	return windows.Handle(brush)
}
