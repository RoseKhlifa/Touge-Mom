package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"educoder-cli/desktop/update"
	"educoder-cli/internal/localapp"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

type fakeEngine struct {
	mu                                sync.Mutex
	rel                               *updater.Release
	checkErr, downloadErr, restartErr error
	checks, downloads                 int
	manual                            []bool
	restarted                         chan struct{}
}

func (f *fakeEngine) Check(ctx context.Context) (*updater.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	f.manual = append(f.manual, update.IsManual(ctx))
	return f.rel, f.checkErr
}

func (f *fakeEngine) DownloadAndInstall(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads++
	return f.downloadErr
}

func (f *fakeEngine) Restart(context.Context) error {
	f.mu.Lock()
	err := f.restartErr
	f.mu.Unlock()
	f.restarted <- struct{}{}
	return err
}

func offer(version string) *updater.Release {
	return &updater.Release{
		Version: version, Notes: "## 新功能", Artifact: updater.Artifact{Filename: "TougeMom-" + version + "-windows-amd64.exe", Size: 1234},
		Metadata: map[string]any{update.MetaRequired: false, update.MetaReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v" + version},
	}
}

func testUpdates(t *testing.T, e *fakeEngine, current string, installable string) (*updates, string) {
	t.Helper()
	dir := t.TempDir()
	if e.restarted == nil {
		e.restarted = make(chan struct{}, 4)
	}
	u := newUpdates(e, dir, current, func() string { return installable }, t.Logf)
	return u, dir
}

func waitRestart(t *testing.T, e *fakeEngine) {
	t.Helper()
	select {
	case <-e.restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("no restart")
	}
}

func TestAnUpdateIsDownloadedAndInstalledWithARestart(t *testing.T) {
	defer func(old time.Duration) { applyDelay = old }(applyDelay)
	applyDelay = time.Millisecond
	e := &fakeEngine{rel: offer("0.1.210")}
	u, dir := testUpdates(t, e, "0.1.203", "")
	var quits []bool
	var mu sync.Mutex
	u.allowQuit = func(on bool) { mu.Lock(); quits = append(quits, on); mu.Unlock() }

	if err := u.Apply(); err == nil {
		t.Fatal("applied before anything was downloaded")
	}
	u.checkOnce(context.Background(), false)
	s := u.Status()
	if s.State != "ready" || s.Version != "0.1.210" || s.Notes != "## 新功能" || s.ReleasePage == "" || s.Current != "0.1.203" || e.downloads != 1 || e.manual[0] {
		t.Fatalf("status %+v downloads %d", s, e.downloads)
	}
	// A ready update waits for the student: the automatic check leaves it.
	u.checkOnce(context.Background(), false)
	if e.checks != 1 {
		t.Fatalf("checked %d times while ready", e.checks)
	}

	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(); err == nil {
		t.Fatal("applied twice")
	}
	waitRestart(t, e)
	data, err := os.ReadFile(filepath.Join(dir, pendingFile))
	var pending pendingUpdate
	if err != nil || json.Unmarshal(data, &pending) != nil || pending.From != "0.1.203" || pending.To != "0.1.210" || pending.PID != os.Getpid() {
		t.Fatalf("pending %s %v", data, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(quits) != 1 || !quits[0] {
		t.Fatalf("quits %v", quits)
	}
}

func TestARestartThatFailsIsTakenBack(t *testing.T) {
	defer func(old time.Duration) { applyDelay = old }(applyDelay)
	applyDelay = time.Millisecond
	e := &fakeEngine{rel: offer("0.1.210"), restartErr: errors.New("helper did not start")}
	u, dir := testUpdates(t, e, "0.1.203", "")
	var mu sync.Mutex
	var quits []bool
	u.allowQuit = func(on bool) { mu.Lock(); quits = append(quits, on); mu.Unlock() }
	u.checkOnce(context.Background(), false)
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	waitRestart(t, e)
	deadline := time.Now().Add(5 * time.Second)
	for u.Status().State != "error" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s := u.Status(); s.State != "error" || s.Reason == "" {
		t.Fatalf("status %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the record of the restart stayed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(quits) != 2 || !quits[0] || quits[1] {
		t.Fatalf("quits %v", quits)
	}
}

func TestWhatACheckFindsIsShown(t *testing.T) {
	for name, tc := range map[string]struct {
		engine      *fakeEngine
		installable string
		state       string
		downloads   int
	}{
		"up to date":       {&fakeEngine{}, "", "up_to_date", 0},
		"offline":          {&fakeEngine{checkErr: errors.New("no route")}, "", "error", 0},
		"download failed":  {&fakeEngine{rel: offer("0.1.210"), downloadErr: errors.New("digest mismatch")}, "", "error", 1},
		"read-only folder": {&fakeEngine{rel: offer("0.1.210")}, "没有权限替换程序所在的文件夹", "manual", 0},
		"disabled by the release": {&fakeEngine{rel: func() *updater.Release {
			rel := offer("0.1.210")
			rel.Metadata[update.MetaManual] = "disabled"
			return rel
		}()}, "", "manual", 0},
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := testUpdates(t, tc.engine, "0.1.203", tc.installable)
			u.checkOnce(context.Background(), false)
			s := u.Status()
			if s.State != tc.state || tc.engine.downloads != tc.downloads || s.CheckedAt == nil {
				t.Fatalf("status %+v downloads %d", s, tc.engine.downloads)
			}
			if (s.State == "manual" || s.State == "error") && s.Reason == "" {
				t.Fatal("no reason given")
			}
			if s.State == "manual" && (s.Version != "0.1.210" || s.ReleasePage == "") {
				t.Fatalf("a manual update names no release: %+v", s)
			}
		})
	}
}

func TestTheNextRunSaysHowTheRestartWent(t *testing.T) {
	write := func(dir string, p pendingUpdate) {
		data, _ := json.Marshal(p)
		if err := os.WriteFile(filepath.Join(dir, pendingFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	write(dir, pendingUpdate{From: "0.1.203", To: "0.1.210", PID: 1, At: time.Now()})
	ok := newUpdates(&fakeEngine{}, dir, "0.1.210", func() string { return "" }, t.Logf)
	if r := ok.Status().Result; r == nil || !r.OK || r.Version != "0.1.210" || r.From != "0.1.203" {
		t.Fatalf("result %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the record was not used up")
	}

	// The old version is still running: the swap failed. The helper's log
	// goes into the program's log, and the automatic checks leave that
	// version alone for a day; a check the student asks for tries again.
	pid := 990000 + os.Getpid()%9999
	helperLog := filepath.Join(os.TempDir(), "wails-update-"+strconv.Itoa(pid)+".log")
	if err := os.WriteFile(helperLog, []byte("replace (attempt 1): access denied\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	signal := filepath.Join(os.TempDir(), "wails-update-"+strconv.Itoa(pid)+"-1796796089281079100.ready")
	if err := os.WriteFile(signal, []byte("ready\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	write(dir, pendingUpdate{From: "0.1.203", To: "0.1.210", PID: pid, At: time.Now()})
	e := &fakeEngine{rel: offer("0.1.210")}
	var logged []string
	failed := newUpdates(e, dir, "0.1.203", func() string { return "" }, func(format string, args ...any) { logged = append(logged, format) })
	if r := failed.Status().Result; r == nil || r.OK {
		t.Fatalf("result %+v", r)
	}
	if _, err := os.Stat(helperLog); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the helper's log stayed")
	}
	if _, err := os.Stat(signal); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the helper's start signal stayed")
	}
	if len(logged) < 2 || logged[len(logged)-1] != "更新程序: %s" {
		t.Fatalf("logged %v", logged)
	}
	failed.checkOnce(context.Background(), false)
	if s := failed.Status(); s.State != "manual" || e.downloads != 0 || s.Result == nil {
		t.Fatalf("automatic check after a failure: %+v", s)
	}
	failed.checkOnce(context.Background(), true)
	if s := failed.Status(); s.State != "ready" || e.downloads != 1 || !e.manual[1] {
		t.Fatalf("check the student asked for: %+v", s)
	}

	// A record from another version, or an old one, is ignored.
	write(dir, pendingUpdate{From: "0.1.100", To: "0.1.101", PID: 1, At: time.Now()})
	if r := newUpdates(&fakeEngine{}, dir, "0.1.210", func() string { return "" }, t.Logf).Status().Result; r != nil {
		t.Fatalf("result %+v", r)
	}
	write(dir, pendingUpdate{From: "0.1.203", To: "0.1.210", PID: 1, At: time.Now().Add(-30 * 24 * time.Hour)})
	if r := newUpdates(&fakeEngine{}, dir, "0.1.210", func() string { return "" }, t.Logf).Status().Result; r != nil {
		t.Fatalf("result %+v", r)
	}
}

func TestChecksFollowTheSettingAndTheStudent(t *testing.T) {
	defer func(old time.Duration) { firstCheckDelay = old }(firstCheckDelay)
	firstCheckDelay = 10 * time.Millisecond
	e := &fakeEngine{}
	u, _ := testUpdates(t, e, "0.1.203", "")
	u.SetAuto(false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.run(ctx); close(done) }()
	time.Sleep(100 * time.Millisecond)
	e.mu.Lock()
	automatic := e.checks
	e.mu.Unlock()
	if automatic != 0 {
		t.Fatalf("checked %d times with automatic checks off", automatic)
	}
	// What the last check found is not this one's answer.
	u.set(func(s *localapp.UpdateStatus) { s.State = "up_to_date" })
	u.Check()
	if state := u.Status().State; state != "checking" {
		t.Fatalf("asked to check, the status says %q", state)
	}
	deadline := time.Now().Add(5 * time.Second)
	for u.Status().State != "up_to_date" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.checks != 1 || !e.manual[0] {
		t.Fatalf("checks %d manual %v", e.checks, e.manual)
	}
}

func TestLeftoversOfEarlierUpdatesAreSwept(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "TougeMom.exe")
	old, fresh := filepath.Join(dir, "wails-update-1"), filepath.Join(dir, "wails-update-2")
	for _, folder := range []string{old, fresh} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(old, day, day); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{target, target + ".old.123", filepath.Join(dir, "notes.txt")} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sweepUpdateLeftovers(target)
	for name, want := range map[string]bool{old: false, fresh: true, target: true, target + ".old.123": false, filepath.Join(dir, "notes.txt"): true} {
		if _, err := os.Stat(name); (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", filepath.Base(name), err == nil, want)
		}
	}
	if !writable(dir) || writable(filepath.Join(dir, "missing")) {
		t.Fatal("writable")
	}
}

var _ localapp.Updates = (*updates)(nil)
