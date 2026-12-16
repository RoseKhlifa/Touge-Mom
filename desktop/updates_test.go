package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"educoder-cli/desktop/update"
	"educoder-cli/internal/localapp"
	"educoder-cli/internal/release"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

type fakeEngine struct {
	mu                                sync.Mutex
	rel                               *updater.Release
	checkErr, downloadErr, restartErr error
	checks, downloads                 int
	manual                            []bool
	restarted                         chan struct{}
	// hold, when set, keeps a download going until its context ends.
	hold bool
}

func (f *fakeEngine) Check(ctx context.Context) (*updater.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	f.manual = append(f.manual, update.IsManual(ctx))
	return f.rel, f.checkErr
}

func (f *fakeEngine) DownloadAndInstall(ctx context.Context) error {
	f.mu.Lock()
	f.downloads++
	hold, err := f.hold, f.downloadErr
	f.mu.Unlock()
	if hold {
		<-ctx.Done()
		return ctx.Err()
	}
	return err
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
		Metadata: map[string]any{
			update.MetaRequired: false, update.MetaReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v" + version,
			update.MetaHistory: []release.HistoryEntry{{Version: version, Date: "2026-12-20", Title: "新版本", Notes: "## 新功能"}},
		},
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

// waitState waits for the status to reach state.
func waitState(t *testing.T, u *updates, state string) localapp.UpdateStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := u.Status()
		if s.State == state {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %+v, waiting for %s", s, state)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// download has the updater fetch what its last check found.
func download(t *testing.T, u *updates, want string) localapp.UpdateStatus {
	t.Helper()
	if err := u.Download(); err != nil {
		t.Fatal(err)
	}
	return waitState(t, u, want)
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
	if err := u.Download(); err == nil {
		t.Fatal("downloaded before a check found anything")
	}
	// A check finds the release; the student starts the download.
	u.checkOnce(context.Background(), originStart)
	s := u.Status()
	if s.State != "available" || s.Version != "0.1.210" || s.Notes != "## 新功能" || s.ReleasePage == "" || s.Current != "0.1.203" || s.Total != 1234 ||
		len(s.History) != 1 || s.History[0].Title != "新版本" ||
		s.Check != 1 || s.Origin != originStart || e.downloads != 0 || e.manual[0] {
		t.Fatalf("status %+v downloads %d", s, e.downloads)
	}
	if s := download(t, u, "ready"); s.Written != s.Total {
		t.Fatalf("status %+v", s)
	}
	// A ready update waits for the student: checks leave it.
	u.checkOnce(context.Background(), originHourly)
	u.checkOnce(context.Background(), originManual)
	if e.checks != 1 {
		t.Fatalf("checked %d times while ready", e.checks)
	}

	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if !u.Status().Restarting {
		t.Fatal("the status does not say the program restarts")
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

func TestARestartThatFailsCanBeTriedAgain(t *testing.T) {
	defer func(old time.Duration) { applyDelay = old }(applyDelay)
	applyDelay = time.Millisecond
	e := &fakeEngine{rel: offer("0.1.210"), restartErr: errors.New("helper did not start")}
	u, dir := testUpdates(t, e, "0.1.203", "")
	var mu sync.Mutex
	var quits []bool
	u.allowQuit = func(on bool) { mu.Lock(); quits = append(quits, on); mu.Unlock() }
	u.checkOnce(context.Background(), originManual)
	download(t, u, "ready")
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	waitRestart(t, e)
	deadline := time.Now().Add(5 * time.Second)
	for u.Status().Reason == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s := u.Status(); s.State != "ready" || s.Reason == "" || s.Restarting {
		t.Fatalf("status %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the record of the restart stayed: %v", err)
	}
	mu.Lock()
	if len(quits) != 2 || !quits[0] || quits[1] {
		t.Fatalf("quits %v", quits)
	}
	mu.Unlock()
	// The downloaded update is still there to restart into.
	e.mu.Lock()
	e.restartErr = nil
	e.mu.Unlock()
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	waitRestart(t, e)
	if s := u.Status(); s.Reason != "" {
		t.Fatalf("status %+v", s)
	}
}

func TestWhatACheckFindsIsShown(t *testing.T) {
	for name, tc := range map[string]struct {
		engine      *fakeEngine
		installable string
		state       string
	}{
		"up to date":       {&fakeEngine{}, "", "up_to_date"},
		"offline":          {&fakeEngine{checkErr: errors.New("no route")}, "", "error"},
		"newer":            {&fakeEngine{rel: offer("0.1.210")}, "", "available"},
		"read-only folder": {&fakeEngine{rel: offer("0.1.210")}, "没有权限替换程序所在的文件夹", "manual"},
		"disabled by the release": {&fakeEngine{rel: func() *updater.Release {
			rel := offer("0.1.210")
			rel.Metadata[update.MetaManual] = "disabled"
			return rel
		}()}, "", "manual"},
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := testUpdates(t, tc.engine, "0.1.203", tc.installable)
			u.checkOnce(context.Background(), originHourly)
			s := u.Status()
			if s.State != tc.state || tc.engine.downloads != 0 || s.CheckedAt == nil || s.Check != 1 || s.Origin != originHourly {
				t.Fatalf("status %+v downloads %d", s, tc.engine.downloads)
			}
			if (s.State == "manual" || s.State == "error") && s.Reason == "" {
				t.Fatal("no reason given")
			}
			if s.State == "error" && s.Stage != "check" {
				t.Fatalf("a failed check: %+v", s)
			}
			if s.State == "manual" && (s.Version != "0.1.210" || s.ReleasePage == "" || u.Download() == nil) {
				t.Fatalf("a manual update: %+v", s)
			}
		})
	}
}

func TestADownloadCanBeStoppedAndTriedAgain(t *testing.T) {
	e := &fakeEngine{rel: offer("0.1.210"), hold: true}
	u, _ := testUpdates(t, e, "0.1.203", "")
	u.checkOnce(context.Background(), originStart)
	if err := u.Download(); err != nil {
		t.Fatal(err)
	}
	if s := u.Status(); s.State != "downloading" {
		t.Fatalf("status %+v", s)
	}
	u.progress(600, 1234)
	if s := u.Status(); s.Written != 600 || s.Total != 1234 {
		t.Fatalf("progress %+v", s)
	}
	// Asking again while it downloads changes nothing; a check waits.
	if err := u.Download(); err != nil {
		t.Fatal(err)
	}
	u.checkOnce(context.Background(), originManual)
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.mu.Lock()
		checks, downloads := e.checks, e.downloads
		e.mu.Unlock()
		if checks == 1 && downloads == 1 {
			break
		}
		if checks != 1 || downloads > 1 || time.Now().After(deadline) {
			t.Fatalf("checks %d downloads %d", checks, downloads)
		}
		time.Sleep(2 * time.Millisecond)
	}
	// Stopping it leaves the release to download again.
	u.Cancel()
	if s := u.Status(); s.State != "available" || s.Version != "0.1.210" {
		t.Fatalf("stopped: %+v", s)
	}
	u.Cancel()

	// A download that fails says so, and can be tried again.
	e.mu.Lock()
	e.hold, e.downloadErr = false, errors.New("no route")
	e.mu.Unlock()
	if s := download(t, u, "error"); s.Stage != "download" || s.Reason != "下载更新失败，请检查网络后重试" || s.Version != "0.1.210" {
		t.Fatalf("failed download: %+v", s)
	}
	e.mu.Lock()
	e.downloadErr = fmt.Errorf("feed: %w", update.ErrDigest)
	e.mu.Unlock()
	if s := download(t, u, "error"); s.Reason != "更新包校验失败，请稍后重试" {
		t.Fatalf("a download that is not the release: %+v", s)
	}
	e.mu.Lock()
	e.downloadErr = nil
	e.mu.Unlock()
	download(t, u, "ready")
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.downloads != 4 {
		t.Fatalf("downloads %d", e.downloads)
	}
}

// An automatic check that fails leaves what the last one found; one the
// student asked for says it failed.
func TestAFailedCheckKeepsWhatWasFound(t *testing.T) {
	e := &fakeEngine{rel: offer("0.1.210")}
	u, _ := testUpdates(t, e, "0.1.203", "")
	u.checkOnce(context.Background(), originStart)
	e.mu.Lock()
	e.checkErr = errors.New("no route")
	e.mu.Unlock()
	u.checkOnce(context.Background(), originHourly)
	if s := u.Status(); s.State != "available" || s.Check != 1 || s.Origin != originStart {
		t.Fatalf("after a failed hourly check: %+v", s)
	}
	u.checkOnce(context.Background(), originManual)
	if s := u.Status(); s.State != "error" || s.Stage != "check" || s.Check != 2 || s.Origin != originManual {
		t.Fatalf("after a failed check the student asked for: %+v", s)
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
	failed.checkOnce(context.Background(), originStart)
	if s := failed.Status(); s.State != "manual" || e.downloads != 0 || s.Result == nil {
		t.Fatalf("automatic check after a failure: %+v", s)
	}
	failed.checkOnce(context.Background(), originManual)
	if s := failed.Status(); s.State != "available" || !e.manual[1] {
		t.Fatalf("check the student asked for: %+v", s)
	}
	if s := download(t, failed, "ready"); s.Result == nil {
		t.Fatalf("download the student asked for: %+v", s)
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
	u.SetAuto(true)
	u.SetAuto(false)
	if state := u.Status().State; state != "idle" {
		t.Fatalf("with automatic checks off the status says %q", state)
	}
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
	s := waitState(t, u, "up_to_date")
	cancel()
	<-done
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.checks != 1 || !e.manual[0] || s.Origin != originManual || s.Check != 1 {
		t.Fatalf("checks %d manual %v status %+v", e.checks, e.manual, s)
	}
}

// With automatic checks on, the status says a check is coming before the
// program has made it, so the window watches for its outcome.
func TestTheCheckAtStartIsAwaited(t *testing.T) {
	defer func(old time.Duration) { firstCheckDelay = old }(firstCheckDelay)
	firstCheckDelay = 10 * time.Millisecond
	e := &fakeEngine{rel: offer("0.1.210")}
	u, _ := testUpdates(t, e, "0.1.203", "")
	u.SetAuto(true)
	if state := u.Status().State; state != "checking" {
		t.Fatalf("before the check at start the status says %q", state)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go u.run(ctx)
	if s := waitState(t, u, "available"); s.Origin != originStart || s.Check != 1 || e.manual[0] {
		t.Fatalf("status %+v", s)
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
