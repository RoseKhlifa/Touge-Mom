//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"educoder-cli/desktop/update"

	"golang.org/x/sys/windows/registry"
)

// uninstallKey is the installer's entry in “Apps & features”
// (build/windows/nsis: the company and product names).
const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Touge Mom头歌妈妈`

// updateTarget is the program file an update replaces.
func updateTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// installable says why this copy cannot replace itself; "" when it can. The
// installer puts the program in the student's own folder, and a copy run
// without installing sits wherever it was saved.
func installable() string {
	if update.Kind(runtime.GOOS, runtime.GOARCH) == "" {
		return "这台电脑的处理器不支持自动更新"
	}
	target, err := updateTarget()
	if err != nil {
		return "找不到程序文件"
	}
	if !writable(filepath.Dir(target)) {
		return "没有权限替换程序所在的文件夹"
	}
	return ""
}

// recordInstalledVersion keeps the version “Apps & features” shows in step
// when an update replaced the installed program. A copy run without
// installing has no entry and is left alone.
func recordInstalledVersion(version string) {
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	location, _, err := key.GetStringValue("InstallLocation")
	if err != nil {
		return
	}
	target, err := updateTarget()
	if err != nil || !strings.EqualFold(filepath.Clean(location), filepath.Dir(target)) {
		return
	}
	if shown, _, err := key.GetStringValue("DisplayVersion"); err == nil && shown == version {
		return
	}
	_ = key.SetStringValue("DisplayVersion", version)
}
