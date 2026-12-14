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

	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	checkInterval = time.Hour
	// failedRetry keeps a version that failed to install from being
	// downloaded again by the automatic checks for a day.
	failedRetry = 24 * time.Hour
	// pendingFile records a restart into an update for the next run.
	pendingFile = "update-pending.json"
)

var (
	// The first check waits until the window and a resumed sign-in have
	// settled; later ones follow every checkInterval.
	firstCheckDelay = 15 * time.Second
	// applyDelay lets the window receive the answer to "restart now" before
	// the program quits.
	applyDelay = 300 * time.Millisecond
)

// engine is what updates uses of Wails' updater (*updater.Updater): find a
// release, download and check it, and restart into it.
type engine interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// updates is the program's in-app updater (localapp.Updates). It checks the
// signed update feed (package update) shortly after start and then every
// hour, has Wails download and check a newer release in the background, and
// restarts into it when the student agrees. Jobs the restart stops carry on
// afterwards like after any quit. The restart is recorded in pendingFile, so
// the next run can say whether it worked.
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

	mu       sync.Mutex
	status   localapp.UpdateStatus
	auto     bool
	applying bool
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
		allowQuit: func(bool) {}, trigger: make(chan struct{}, 1), auto: true,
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

// run checks for updates until ctx ends: automatically, while that is on,
// and whenever the student asks.
func (u *updates) run(ctx context.Context) {
	timer := time.NewTimer(firstCheckDelay)
	defer timer.Stop()
	for {
		manual := false
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(checkInterval)
		case <-u.trigger:
			manual = true
		}
		u.mu.Lock()
		auto := u.auto
		u.mu.Unlock()
		if manual || auto {
			u.checkOnce(ctx, manual)
		}
	}
}

// checkOnce looks for a newer release and, if this copy can replace itself,
// downloads it; the status says how far it got.
func (u *updates) checkOnce(ctx context.Context, manual bool) {
	u.mu.Lock()
	if u.applying || (u.status.State == "ready" && !manual) {
		u.mu.Unlock()
		return
	}
	u.status.State, u.status.Reason = "checking", ""
	u.mu.Unlock()

	checkCtx := ctx
	if manual {
		checkCtx = update.WithManual(ctx)
	}
	rel, err := u.engine.Check(checkCtx)
	now := time.Now()
	if err != nil {
		if ctx.Err() == nil {
			u.logf("检查更新失败: %v", err)
		}
		u.set(func(s *localapp.UpdateStatus) {
			s.State, s.Reason, s.CheckedAt = "error", "检查更新失败，稍后会自动再试", &now
		})
		return
	}
	if rel == nil {
		u.set(func(s *localapp.UpdateStatus) {
			*s = localapp.UpdateStatus{State: "up_to_date", Current: u.current, CheckedAt: &now, Result: s.Result}
		})
		return
	}
	required, _ := rel.Metadata[update.MetaRequired].(bool)
	page, _ := rel.Metadata[update.MetaReleasePage].(string)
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
	u.mu.Lock()
	if reason == "" && !manual && u.failed == rel.Version && now.Sub(u.failedAt) < failedRetry {
		reason = "上次自动更新到这个版本没有成功"
	}
	u.status = localapp.UpdateStatus{
		State: "downloading", Current: u.current, Version: rel.Version, Notes: rel.Notes, ReleasePage: page,
		Required: required, Total: rel.Artifact.Size, CheckedAt: &now, Result: u.status.Result,
	}
	if reason != "" {
		u.status.State, u.status.Reason, u.status.Total = "manual", reason, 0
	}
	u.mu.Unlock()
	if reason != "" {
		return
	}
	if err := u.engine.DownloadAndInstall(ctx); err != nil {
		if ctx.Err() == nil {
			u.logf("下载更新 %s 失败: %v", rel.Version, err)
		}
		u.set(func(s *localapp.UpdateStatus) {
			s.State, s.Reason = "error", "下载更新失败，稍后会自动再试"
		})
		return
	}
	u.logf("更新 %s 已下载并核对，等待重启", rel.Version)
	u.set(func(s *localapp.UpdateStatus) { s.State, s.Written = "ready", s.Total })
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
// check's outcome rather than reading the last one's.
func (u *updates) Check() {
	u.mu.Lock()
	if !u.applying && u.status.State != "checking" && u.status.State != "downloading" {
		u.status.State, u.status.Reason = "checking", ""
	}
	u.mu.Unlock()
	select {
	case u.trigger <- struct{}{}:
	default:
	}
}

// SetAuto implements localapp.Updates.
func (u *updates) SetAuto(on bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.auto = on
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
	version := u.status.Version
	u.mu.Unlock()

	pending := pendingUpdate{From: u.current, To: version, PID: os.Getpid(), At: time.Now()}
	data, _ := json.Marshal(pending)
	name := filepath.Join(u.dataDir, pendingFile)
	if err := os.WriteFile(name, data, 0o600); err != nil {
		u.logf("无法记录更新: %v", err)
		u.set(func(*localapp.UpdateStatus) { u.applying = false })
		return errors.New("无法记录更新，请稍后再试")
	}
	go func() {
		time.Sleep(applyDelay)
		u.logf("重启到 %s", version)
		u.allowQuit(true)
		if err := u.engine.Restart(context.Background()); err != nil {
			u.logf("重启更新失败: %v", err)
			u.allowQuit(false)
			_ = os.Remove(name)
			u.set(func(s *localapp.UpdateStatus) {
				u.applying = false
				s.State, s.Reason = "error", "没能重启到新版本，请稍后再试"
			})
		}
	}()
	return nil
}
