package main

import (
	"os"
	"path/filepath"
	"time"
)

// writable reports whether files can be created in dir: Wails downloads an
// update next to the program and swaps it in there.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".tougemom-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// sweepUpdateLeftovers removes what earlier updates left next to the
// program: download folders Wails never installed (a day old, so never one in
// use) and, on Windows, a replaced program the system still held when it was
// renamed aside.
func sweepUpdateLeftovers(target string) {
	folders, _ := filepath.Glob(filepath.Join(filepath.Dir(target), "wails-update-*"))
	for _, folder := range folders {
		if info, err := os.Stat(folder); err == nil && info.IsDir() && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(folder)
		}
	}
	asides, _ := filepath.Glob(target + ".old.*")
	for _, aside := range asides {
		_ = os.Remove(aside)
	}
}
