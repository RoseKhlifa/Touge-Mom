package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
