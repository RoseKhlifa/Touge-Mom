//go:build windows

package update

import (
	"net/url"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The proxy in Windows' settings (Settings → Network → Proxy), which Clash,
// v2rayN and the like set when they act as the system proxy: a fixed
// address or a proxy auto-config script. Automatic detection (WPAD) is
// left out: it is on by default, almost never finds anything, and can take
// seconds to say so.

var (
	winhttp                    = windows.NewLazySystemDLL("winhttp.dll")
	kernel32                   = windows.NewLazySystemDLL("kernel32.dll")
	procGetIEProxyConfig       = winhttp.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHTTPOpen            = winhttp.NewProc("WinHttpOpen")
	procWinHTTPGetProxyForURL  = winhttp.NewProc("WinHttpGetProxyForUrl")
	procWinHTTPCloseHandle     = winhttp.NewProc("WinHttpCloseHandle")
	procGlobalFree             = kernel32.NewProc("GlobalFree")
	winHTTPAccessTypeNoProxy   = uintptr(1)
	winHTTPAccessTypeNamed     = uint32(3)
	winHTTPAutoProxyConfigURL  = uint32(2)
	winHTTPAutoLogonIfRequired = int32(1)
)

// WINHTTP_CURRENT_USER_IE_PROXY_CONFIG
type ieProxyConfig struct {
	autoDetect    int32
	autoConfigURL *uint16
	proxy         *uint16
	proxyBypass   *uint16
}

// WINHTTP_AUTOPROXY_OPTIONS
type autoProxyOptions struct {
	flags                 uint32
	autoDetectFlags       uint32
	autoConfigURL         *uint16
	reserved1             uintptr
	reserved2             uint32
	autoLogonIfChallenged int32
}

// WINHTTP_PROXY_INFO
type winHTTPProxyInfo struct {
	accessType  uint32
	proxy       *uint16
	proxyBypass *uint16
}

func osProxy(target *url.URL) *url.URL {
	if procGetIEProxyConfig.Find() != nil {
		return nil
	}
	var config ieProxyConfig
	if ok, _, _ := procGetIEProxyConfig.Call(uintptr(unsafe.Pointer(&config))); ok == 0 {
		return nil
	}
	defer globalFree(config.autoConfigURL)
	defer globalFree(config.proxy)
	defer globalFree(config.proxyBypass)
	if script := windows.UTF16PtrToString(config.autoConfigURL); strings.TrimSpace(script) != "" {
		if proxy, decided := scriptProxy(target, script); decided {
			return proxy
		}
	}
	return pickProxy(target, windows.UTF16PtrToString(config.proxy), windows.UTF16PtrToString(config.proxyBypass))
}

// scriptProxy asks Windows what the proxy auto-config script at script
// says for target; decided is false when it could not tell.
func scriptProxy(target *url.URL, script string) (proxy *url.URL, decided bool) {
	agent, _ := windows.UTF16PtrFromString("TougeMom")
	session, _, _ := procWinHTTPOpen.Call(uintptr(unsafe.Pointer(agent)), winHTTPAccessTypeNoProxy, 0, 0, 0)
	if session == 0 {
		return nil, false
	}
	defer procWinHTTPCloseHandle.Call(session)
	address, err := windows.UTF16PtrFromString(target.String())
	if err != nil {
		return nil, false
	}
	scriptURL, err := windows.UTF16PtrFromString(script)
	if err != nil {
		return nil, false
	}
	options := autoProxyOptions{flags: winHTTPAutoProxyConfigURL, autoConfigURL: scriptURL, autoLogonIfChallenged: winHTTPAutoLogonIfRequired}
	var info winHTTPProxyInfo
	if ok, _, _ := procWinHTTPGetProxyForURL.Call(session, uintptr(unsafe.Pointer(address)), uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&info))); ok == 0 {
		return nil, false
	}
	defer globalFree(info.proxy)
	defer globalFree(info.proxyBypass)
	if info.accessType != winHTTPAccessTypeNamed {
		return nil, true
	}
	return pickProxy(target, windows.UTF16PtrToString(info.proxy), windows.UTF16PtrToString(info.proxyBypass)), true
}

func globalFree(p *uint16) {
	if p != nil {
		procGlobalFree.Call(uintptr(unsafe.Pointer(p)))
	}
}
