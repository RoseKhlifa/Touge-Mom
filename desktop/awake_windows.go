package main

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	powerCreateRequest = kernel32.NewProc("PowerCreateRequest")
	powerSetRequest    = kernel32.NewProc("PowerSetRequest")
	powerClearRequest  = kernel32.NewProc("PowerClearRequest")
)

// reasonContext is REASON_CONTEXT holding a simple reason string; the padding
// is the rest of its union.
type reasonContext struct {
	version uint32
	flags   uint32
	reason  *uint16
	_       [2]uintptr
}

const (
	powerRequestContextSimpleString = 0x1
	powerRequestSystemRequired      = 1
)

// stayAwake keeps Windows from going to sleep by itself until the returned
// function is called; the screen may still turn off, and closing a laptop's
// lid still puts it to sleep. powercfg /requests lists the reason.
func stayAwake(reason string) (func(), error) {
	text, err := windows.UTF16PtrFromString(reason)
	if err != nil {
		return nil, err
	}
	context := reasonContext{flags: powerRequestContextSimpleString, reason: text}
	handle, _, callErr := powerCreateRequest.Call(uintptr(unsafe.Pointer(&context)))
	runtime.KeepAlive(text)
	if handle == 0 || windows.Handle(handle) == windows.InvalidHandle {
		return nil, callErr
	}
	if ok, _, callErr := powerSetRequest.Call(handle, powerRequestSystemRequired); ok == 0 {
		_ = windows.CloseHandle(windows.Handle(handle))
		return nil, callErr
	}
	return func() {
		_, _, _ = powerClearRequest.Call(handle, powerRequestSystemRequired)
		_ = windows.CloseHandle(windows.Handle(handle))
	}, nil
}
