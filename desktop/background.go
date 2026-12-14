package main

import (
	"context"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"educoder-cli/internal/localapp"
	"educoder-cli/internal/web"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// background is the program at work with its window closed: the tray icon,
// which shows whether jobs run, the system notifications when jobs end, and
// keeping the computer awake while they run. The student's choices
// (localapp.Background) apply as soon as they change.
type background struct {
	app      *application.App
	notifier *notifications.NotificationService
	// ready is set once the notifier started; notices before then are dropped.
	ready atomic.Bool
	local func() *localapp.App
	// active counts the jobs queued or running.
	active func() int
	window func() *application.WebviewWindow
	// open shows the window; quit quits, asking first while jobs run.
	open, quit func()

	tray   *application.SystemTray
	menu   *application.Menu
	status *application.MenuItem

	mu sync.Mutex
	// shown is the status the tray shows.
	shown string
	// release ends keeping the computer awake; nil when it may sleep.
	release func()
	// asked records that macOS was asked to allow notifications.
	asked bool
}

// refreshEvery is how often the tray and keeping awake follow the jobs.
const refreshEvery = 2 * time.Second

// newBackground puts the icon in the tray (the menu bar on macOS) once the
// application runs, with the menu set first so that Wails gives the icon its
// usual buttons.
func newBackground(app *application.App, icon []byte, local func() *localapp.App, active func() int, window func() *application.WebviewWindow, open, quit func()) *background {
	b := &background{app: app, notifier: notifications.New(), local: local, active: active, window: window, open: open, quit: quit, shown: statusLine(0)}
	b.menu = application.NewMenu()
	b.menu.Add("打开头歌妈妈").OnClick(func(*application.Context) { b.open() })
	b.status = b.menu.Add(b.shown).SetEnabled(false)
	b.menu.AddSeparator()
	b.menu.Add("退出头歌妈妈").OnClick(func(*application.Context) { b.quit() })
	b.tray = app.SystemTray.New().SetMenu(b.menu)
	if len(icon) > 0 {
		b.tray.SetIcon(icon)
	}
	b.tray.SetTooltip(appName)
	if runtime.GOOS == "windows" {
		// A click opens the window; the menu is on the right button.
		b.tray.OnClick(func() { b.open() })
	}
	return b
}

// start starts the notifications and following the jobs, once the
// application has started.
func (b *background) start(ctx context.Context) {
	// The notifier is started here rather than as a Wails service, whose
	// failure would stop the program: without notifications it still works.
	// It starts on the window's thread, as a service would: on Windows it
	// registers there to hear about clicks on its notifications.
	b.notifier.OnNotificationResponse(func(notifications.NotificationResult) { b.open() })
	go func() {
		err := application.InvokeSyncWithError(func() error { return b.notifier.ServiceStartup(ctx, application.ServiceOptions{}) })
		if err != nil {
			log.Println("无法使用系统通知:", err)
			return
		}
		b.ready.Store(true)
	}()
	go b.run(ctx)
}

// run follows the jobs until ctx ends, then lets the computer sleep again.
func (b *background) run(ctx context.Context) {
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	defer b.keepAwake(false)
	for {
		b.refresh()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (b *background) refresh() {
	local := b.local()
	if local == nil {
		return
	}
	active, choices := b.active(), local.Background()
	line := statusLine(active)
	b.mu.Lock()
	changed := line != b.shown
	b.shown = line
	ask := active > 0 && choices.Notify && !b.asked && runtime.GOOS == "darwin"
	if ask {
		b.asked = true
	}
	b.mu.Unlock()
	if changed {
		application.InvokeAsync(func() {
			b.status.SetLabel(line)
			b.menu.Update()
		})
		tip := appName
		if active > 0 {
			tip += " · " + line
		}
		b.tray.SetTooltip(tip)
	}
	b.keepAwake(active > 0 && choices.KeepAwake)
	if ask {
		// macOS shows its question once, the first time the program has
		// something to tell.
		go b.authorize()
	}
}

func (b *background) authorize() {
	if !b.ready.Load() {
		return
	}
	if allowed, err := b.notifier.RequestNotificationAuthorization(); err != nil || !allowed {
		log.Println("系统通知没有打开:", allowed, err)
	}
}

// keepAwake keeps the computer from sleeping by itself, or lets it again.
func (b *background) keepAwake(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case on && b.release == nil:
		release, err := stayAwake("头歌妈妈正在做作业")
		if err != nil {
			log.Println("无法阻止电脑睡眠:", err)
			return
		}
		b.release = release
	case !on && b.release != nil:
		b.release()
		b.release = nil
	}
}

// finished tells the student that a job ended, unless they turned the
// notifications off or are looking at the window.
func (b *background) finished(notice web.JobNotice) {
	local := b.local()
	if local == nil || !local.Background().Notify || b.watched() {
		return
	}
	title, body := noticeText(notice, time.Now())
	b.notify("job-"+notice.ID, title, body)
}

// watched reports whether the window is open in front of the student.
func (b *background) watched() bool {
	w := b.window()
	return w != nil && w.IsVisible() && !w.IsMinimised() && w.IsFocused()
}

// notify sends a notification from a goroutine of its own, never from the
// window's thread: on Windows the notification library joins the thread it
// first runs on to COM's multithreaded apartment, which the window's thread,
// in a single-threaded one, cannot join.
func (b *background) notify(id, title, body string) {
	if !b.ready.Load() {
		return
	}
	go func() {
		err := b.notifier.SendNotification(notifications.NotificationOptions{ID: id, Title: title, Body: body, ThreadID: "jobs"})
		if err != nil {
			log.Println("系统通知没有发出去:", err)
		}
	}()
}
