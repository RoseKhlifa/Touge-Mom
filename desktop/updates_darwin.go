//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// updateTarget is the 头歌妈妈.app bundle an update replaces.
func updateTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	for dir := filepath.Dir(exe); dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		if strings.HasSuffix(dir, ".app") {
			return dir, nil
		}
	}
	return "", errors.New("the program is not in an .app bundle")
}

// installable says why this copy cannot replace itself; "" when it can. A
// copy opened from the disk image or from Downloads runs from a read-only
// place macOS chose (App Translocation), and a standard user cannot change
// the Applications folder.
func installable() string {
	target, err := updateTarget()
	if err != nil {
		return "这个版本不能自动更新"
	}
	if strings.Contains(target, "/AppTranslocation/") || strings.HasPrefix(target, "/Volumes/") {
		return "请先把头歌妈妈拖进“应用程序”文件夹，再从那里打开"
	}
	if !writable(filepath.Dir(target)) || !writable(filepath.Join(target, "Contents")) {
		return "没有权限替换“应用程序”文件夹里的头歌妈妈"
	}
	return ""
}

// recordInstalledVersion has nothing to do on macOS: the bundle carries its
// own version.
func recordInstalledVersion(string) {}
