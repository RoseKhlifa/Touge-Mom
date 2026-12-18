package main

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// A second launch, which quits as soon as it finds the program running, only
// adds to the log; the copy that runs starts it over once it has passed the
// limit and goes on writing to the new one.
func TestOnlyTheRunningCopyStartsTheLogOver(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "client.log")
	if err := os.WriteFile(name, bytes.Repeat([]byte("x"), logLimit+1), 0o600); err != nil {
		t.Fatal(err)
	}
	closeLog := func(l *clientLog) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.file != nil {
			_ = l.file.Close()
			l.file = nil
		}
	}
	opened := func() *clientLog {
		t.Helper()
		l, err := openLog(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			log.SetOutput(os.Stderr)
			closeLog(l)
		})
		return l
	}
	running := opened()
	second := opened()
	log.Print("second launch")
	closeLog(second)
	if _, err := os.Stat(name + ".1"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the second launch moved the log: %v", err)
	}

	running.trim()
	log.SetOutput(running)
	log.Print("still running")
	old, err := os.ReadFile(name + ".1")
	if err != nil || len(old) <= logLimit || !strings.Contains(string(old), "second launch") {
		t.Fatalf("the earlier log: %d bytes, %v", len(old), err)
	}
	now, err := os.ReadFile(name)
	if err != nil || !strings.Contains(string(now), "still running") || strings.HasPrefix(string(now), "xx") {
		t.Fatalf("the new log: %q %v", now, err)
	}
	// A log under the limit is kept as it is.
	running.trim()
	if again, err := os.ReadFile(name); err != nil || !bytes.Equal(again, now) {
		t.Fatalf("a short log started over: %q %v", again, err)
	}
}

func TestFitKeepsTheWindowOnScreen(t *testing.T) {
	for _, tc := range []struct{ want, least, avail, got int }{
		{1280, 760, 1920, 1280}, // room to spare
		{860, 560, 1040, 860},   // 1920x1080 at 100 %
		{860, 560, 824, 758},    // 1920x1080 at 125 %: 92 % of the work area
		{1280, 760, 1366, 1256}, // a 1366 px wide laptop
		{860, 560, 600, 560},    // a small screen keeps the minimum
		{860, 560, 500, 500},    // but never more than the screen
		{1280, 760, 0, 1280},    // unknown screen
	} {
		if got := fit(tc.want, tc.least, tc.avail); got != tc.got {
			t.Errorf("fit(%d, %d, %d) = %d, want %d", tc.want, tc.least, tc.avail, got, tc.got)
		}
	}
}

func TestTheDataDirectoryGivenWithDataOutlivesARestartIntoAnUpdate(t *testing.T) {
	t.Setenv(dataDirEnv, "")
	if got := chooseDataDir(""); got != "" {
		t.Fatalf("no -data and no environment = %q, want the default", got)
	}
	dir := t.TempDir()
	if got := chooseDataDir(dir); got != dir || os.Getenv(dataDirEnv) != dir {
		t.Fatalf("-data %s = %q, environment %q", dir, got, os.Getenv(dataDirEnv))
	}
	// The version an update starts has no arguments but the environment.
	if got := chooseDataDir(""); got != dir {
		t.Fatalf("after the restart = %q, want %q", got, dir)
	}
	// A relative directory is made absolute: the new version may start elsewhere.
	t.Chdir(dir)
	if got := chooseDataDir("sub"); got != filepath.Join(dir, "sub") {
		t.Fatalf("-data sub = %q", got)
	}
}

func TestTheWindowTakesTheWorkbenchOrTheClientInterface(t *testing.T) {
	workbench := fstest.MapFS{"dist/app.js": {}, "index.html": {}, "assets/brand-logo.png": {Data: []byte("logo")}}
	client := fstest.MapFS{".vite/manifest.json": {Data: []byte("{}")}, "index.html": {}, "assets/brand-logo-Ab12Cd34.png": {Data: []byte("hashed logo")}}
	for name, tc := range map[string]struct {
		files      fs.FS
		built, bar bool
		logo       string
	}{
		"workbench": {workbench, true, false, "logo"},
		"client":    {client, true, true, "hashed logo"},
		"empty":     {fstest.MapFS{"index.html": {}}, false, false, ""},
	} {
		if got := builtInterface(tc.files); got != tc.built {
			t.Errorf("%s: builtInterface = %v, want %v", name, got, tc.built)
		}
		if got := drawsTitleBar(tc.files, ""); got != tc.bar {
			t.Errorf("%s: drawsTitleBar = %v, want %v", name, got, tc.bar)
		}
		logo, err := readIcon(tc.files, "")
		if tc.logo == "" {
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: readIcon error = %v, want not exist", name, err)
			}
		} else if err != nil || string(logo) != tc.logo {
			t.Errorf("%s: readIcon = %q, %v, want %q", name, logo, err, tc.logo)
		}
	}
}

func TestWebTakesTheClientInterfaceBuild(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := interfaceFiles(dir); err == nil {
		t.Fatal("an empty directory was taken for an interface")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".vite"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".vite", "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, got, err := interfaceFiles(dir)
	if err != nil || files != nil || got != dir {
		t.Fatalf("interfaceFiles(%s) = %v, %q, %v", dir, files, got, err)
	}
	if !drawsTitleBar(nil, dir) {
		t.Fatal("the client interface on disk does not draw its title bar")
	}
}
