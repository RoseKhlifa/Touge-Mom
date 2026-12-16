package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"educoder-cli/desktop/update"
	"educoder-cli/internal/localapp"
	"educoder-cli/internal/release"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	checkInterval = time.Hour
	// failedRetry keeps a version that failed to install from being offered
	// again by the automatic checks for a day.
	failedRetry = 24 * time.Hour
	// pendingFile records a restart into an update for the next run.
	pendingFile = "update-pending.json"
	// downloadDir keeps an unfinished download for the next try
	// (updateCacheDir).
	downloadDir = "update-download"
)

// What started a check: the program starting, the hourly round or the
// student.
const (
	originStart  = "start"
	originHourly = "hourly"
	originManual = "manual"
)

var (
	// The check at start follows it closely, so the window, which opens
	// meanwhile, can say what it found; later ones follow every
	// checkInterval.
	firstCheckDelay = 2 * time.Second
	// applyDelay lets the window receive the answer to "restart now" before
	// the program quits.
	applyDelay = 300 * time.Millisecond
	// cancelWait is how long Cancel waits for the download to stop, so the
	// window that asked sees it stopped.
	cancelWait = 3 * time.Second
)

// engine is what updates uses of Wails' updater (*updater.Updater): find a
// release, download and check it, and restart into it.
type engine interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// updates is the program's in-app updater (localapp.Updates). It checks the
// signed update feed (package update) when the program starts and then every
// hour, and whenever the student asks. The window shows what a check found;
// the student starts the download, which Wails checks against the signed
// digest, and the restart into it. Jobs the restart stops carry on afterwards
// like after any quit. The restart is recorded in pendingFile, so the next
// run can say whether it worked.
type updates struct {
	engine  engine
	dataDir string
	current string
	// installable says why this copy cannot replace itself; "" when it can.
	installable func() string
	// allowQuit lets the restart quit without asking about running jobs, and
	// takes that back when the restart fails.
	allowQuit func(bool)
	logf      func(format string, args ...any)
	trigger   chan struct{}

	mu     sync.Mutex
	status localapp.UpdateStatus
	auto   bool
	// started: the time for the check at start has come.
	started  bool
	applying bool
	checks   int
	// ctx is the program's, which downloads run under; stop ends the
	// download under way, and stopped is closed when it has ended.
	ctx     context.Context
	stop    context.CancelFunc
	stopped chan struct{}
	// failed is a version whose installation failed, at failedAt.
	failed   string
	failedAt time.Time
}

type pendingUpdate struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	PID  int       `json:"pid"`
	At   time.Time `json:"at"`
}

func newUpdates(e engine, dataDir, current string, installable func() string, logf func(string, ...any)) *updates {
	u := &updates{
		engine: e, dataDir: dataDir, current: current, installable: installable, logf: logf,
		allowQuit: func(bool) {}, trigger: make(chan struct{}, 1), ctx: context.Background(),
		status: localapp.UpdateStatus{State: "idle", Current: current},
	}
	u.readPending()
	return u
}

// readPending learns how the last restart into an update went: the program
// now running is either the new version or, after a failed swap, the old one.
func (u *updates) readPending() {
	name := filepath.Join(u.dataDir, pendingFile)
	data, err := os.ReadFile(name)
	if err != nil {
		return
	}
	_ = os.Remove(name)
	var p pendingUpdate
	if json.Unmarshal(data, &p) != nil || p.To == "" || time.Since(p.At) > 7*24*time.Hour {
		return
	}
	// Wails' helper leaves its log, and the signal that it started, next to
	// the system's temporary files, named after the version that restarted.
	helperLog := filepath.Join(os.TempDir(), "wails-update-"+strconv.Itoa(p.PID)+".log")
	defer os.Remove(helperLog)
	signals, _ := filepath.Glob(filepath.Join(os.TempDir(), "wails-update-"+strconv.Itoa(p.PID)+"-*.ready"))
	for _, signal := range signals {
		_ = os.Remove(signal)
	}
	switch u.current {
	case p.To:
		u.status.Result = &localapp.UpdateResult{OK: true, Version: p.To, From: p.From}
		u.logf("已从 %s 更新到 %s", p.From, p.To)
	case p.From:
		u.status.Result = &localapp.UpdateResult{OK: false, Version: p.To, From: p.From}
		u.failed, u.failedAt = p.To, p.At
		u.logf("更新到 %s 没有成功，仍在使用 %s", p.To, p.From)
		if f, err := os.Open(helperLog); err == nil {
			text, _ := io.ReadAll(io.LimitReader(f, 32<<10))
			_ = f.Close()
			for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n") {
				u.logf("更新程序: %s", line)
			}
		}
	}
}

// run checks for updates until ctx ends: when the program starts and then
// every hour, while the automatic checks are on, and whenever the student
// asks.
func (u *updates) run(ctx context.Context) {
	u.mu.Lock()
	u.ctx = ctx
	u.mu.Unlock()
	timer := time.NewTimer(firstCheckDelay)
	defer timer.Stop()
	origin := originStart
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(checkInterval)
			u.mu.Lock()
			auto := u.auto
			u.started = true
			u.mu.Unlock()
			if auto {
				u.checkOnce(ctx, origin)
			}
			origin = originHourly
		case <-u.trigger:
			u.checkOnce(ctx, originManual)
		}
	}
}

// checkOnce looks for a newer release; the status says what it found and
// what started it, so the window knows whether to show it.
func (u *updates) checkOnce(ctx context.Context, origin string) {
	manual := origin == originManual
	u.mu.Lock()
	if u.applying || u.status.State == "downloading" || u.status.State == "ready" {
		// What an earlier check found is on its way or waits for the
		// restart; the window shows that.
		u.mu.Unlock()
		return
	}
	previous := u.status
	u.status.State, u.status.Reason, u.status.Stage = "checking", "", ""
	u.mu.Unlock()

	checkCtx := ctx
	if manual {
		checkCtx = update.WithManual(ctx)
	}
	rel, err := u.engine.Check(checkCtx)
	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		u.logf("检查更新失败: %v", err)
	}
	if err != nil && !manual && (previous.State == "available" || previous.State == "manual") {
		// An automatic check that failed takes nothing away: what the last
		// one found still stands.
		u.status = previous
		return
	}
	u.checks++
	next := localapp.UpdateStatus{State: "up_to_date", Current: u.current, CheckedAt: &now, Result: u.status.Result, Check: u.checks, Origin: origin}
	switch {
	case err != nil:
		next.State, next.Stage, next.Reason = "error", "check", "检查更新失败，请检查网络后重试"
	case rel != nil:
		u.describe(&next, rel, manual, now)
	}
	u.status = next
}

// describe puts the release a check found into the status: available when
// this copy can install it, manual when it has to come from the release
// page. u.mu is held.
func (u *updates) describe(s *localapp.UpdateStatus, rel *updater.Release, manual bool, now time.Time) {
	required, _ := rel.Metadata[update.MetaRequired].(bool)
	page, _ := rel.Metadata[update.MetaReleasePage].(string)
	s.History, _ = rel.Metadata[update.MetaHistory].([]release.HistoryEntry)
	s.Version, s.Notes, s.ReleasePage, s.Required, s.Total = rel.Version, rel.Notes, page, required, rel.Artifact.Size
	if !rel.PublishedAt.IsZero() {
		published := rel.PublishedAt
		s.Published = &published
	}
	reason := ""
	switch rel.Metadata[update.MetaManual] {
	case "disabled":
		reason = "这个版本需要从发布页下载安装"
	case "no-file":
		reason = "这个版本没有给这台电脑的自动更新"
	}
	if reason == "" {
		reason = u.installable()
	}
	if reason == "" && !manual && u.failed == rel.Version && now.Sub(u.failedAt) < failedRetry {
		reason = "上次更新到这个版本没有成功"
	}
	s.State = "available"
	if reason != "" {
		s.State, s.Reason, s.Total = "manual", reason, 0
	}
}

func (u *updates) set(change func(*localapp.UpdateStatus)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	change(&u.status)
}

// progress receives the download's progress from the feed.
func (u *updates) progress(written, total int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.status.State == "downloading" {
		u.status.Written, u.status.Total = written, total
	}
}

// Status implements localapp.Updates.
func (u *updates) Status() localapp.UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

// Check implements localapp.Updates: the next pass of run checks at once.
// The status says so straight away, so the window that asked waits for this
// check's outcome rather than reading the last one's. A download under way,
// or one waiting for the restart, is left as it is.
func (u *updates) Check() {
	u.mu.Lock()
	if !u.applying && u.status.State != "checking" && u.status.State != "downloading" && u.status.State != "ready" {
		u.status.State, u.status.Reason, u.status.Stage = "checking", "", ""
	}
	u.mu.Unlock()
	select {
	case u.trigger <- struct{}{}:
	default:
	}
}

// Download implements localapp.Updates: it fetches, in the background, the
// release the last check found, or tries again after a download failed.
func (u *updates) Download() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.applying:
		return errors.New("正在重启更新")
	case u.status.State == "downloading" || u.status.State == "ready":
		return nil
	case u.status.Version == "" || (u.status.State != "available" && (u.status.State != "error" || u.status.Stage != "download")):
		return errors.New("没有可以下载的新版本，请先检查更新")
	}
	ctx, stop := context.WithCancel(u.ctx)
	u.stop, u.stopped = stop, make(chan struct{})
	u.status.State, u.status.Stage, u.status.Reason, u.status.Written = "downloading", "", "", 0
	u.logf("开始下载更新 %s", u.status.Version)
	go u.download(ctx, stop, u.stopped, u.status.Version)
	return nil
}

func (u *updates) download(ctx context.Context, stop context.CancelFunc, stopped chan struct{}, version string) {
	defer close(stopped)
	defer stop()
	err := u.engine.DownloadAndInstall(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.stop = nil
	switch {
	case err == nil:
		u.logf("更新 %s 已下载并核对，等待重启", version)
		u.status.State, u.status.Written = "ready", u.status.Total
	case ctx.Err() != nil:
		u.logf("下载更新 %s 停下了，已下载的部分留着下次接着下", version)
		u.status.State = "available"
	default:
		u.logf("下载更新 %s 失败: %v", version, err)
		u.status.State, u.status.Stage, u.status.Reason = "error", "download", "下载更新失败，请检查网络后重试"
		if errors.Is(err, update.ErrDigest) {
			u.status.Reason = "更新包校验失败，请稍后重试"
		}
	}
}

// Cancel implements localapp.Updates: it stops the download under way and
// waits a moment for it to end; what arrived is kept for the next try.
func (u *updates) Cancel() {
	u.mu.Lock()
	stop, stopped := u.stop, u.stopped
	u.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-stopped:
	case <-time.After(cancelWait):
	}
}

// SetAuto implements localapp.Updates. Before the check at start, the status
// already says one is coming, so the window watches for it.
func (u *updates) SetAuto(on bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.auto = on
	if !u.started && u.checks == 0 {
		switch {
		case on && u.status.State == "idle":
			u.status.State = "checking"
		case !on && u.status.State == "checking":
			u.status.State = "idle"
		}
	}
}

// Apply implements localapp.Updates: it records the restart and, a moment
// later, has Wails quit this program, swap the new one in and start it.
func (u *updates) Apply() error {
	u.mu.Lock()
	if u.status.State != "ready" {
		u.mu.Unlock()
		return errors.New("还没有下载好的更新")
	}
	if u.applying {
		u.mu.Unlock()
		return errors.New("正在重启更新")
	}
	u.applying = true
	u.status.Restarting, u.status.Reason = true, ""
	version := u.status.Version
	u.mu.Unlock()

	pending := pendingUpdate{From: u.current, To: version, PID: os.Getpid(), At: time.Now()}
	data, _ := json.Marshal(pending)
	name := filepath.Join(u.dataDir, pendingFile)
	if err := os.WriteFile(name, data, 0o600); err != nil {
		u.logf("无法记录更新: %v", err)
		u.set(func(s *localapp.UpdateStatus) { u.applying, s.Restarting = false, false })
		return errors.New("无法记录更新，请稍后再试")
	}
	go func() {
		time.Sleep(applyDelay)
		u.logf("重启到 %s", version)
		u.allowQuit(true)
		if err := u.engine.Restart(context.Background()); err != nil {
			// The downloaded update stays where it was: the student can try
			// again.
			u.logf("重启更新失败: %v", err)
			u.allowQuit(false)
			_ = os.Remove(name)
			u.set(func(s *localapp.UpdateStatus) {
				u.applying, s.Restarting = false, false
				s.Reason = "没能重启到新版本，可以再试一次"
			})
		}
	}()
	return nil
}
