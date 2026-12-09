//go:build !windows && !darwin

package main

import (
	"os"
	"path/filepath"
)

func updateTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// installable: releases carry programs for Windows and macOS only.
func installable() string { return "这个系统不支持自动更新" }

func recordInstalledVersion(string) {}
