// Command desktop is 头歌妈妈 on the student's own computer: the single-user
// service (internal/localapp) shown in a Wails window, WebView2 on Windows
// and WKWebView on macOS. The window reaches the service in process; nothing
// listens on the network.
//
// Development, from this directory after npm run build in the repository:
//
//	go run .
//
// The packages in build/ embed the interface (-tags bundle) and drop Wails'
// development tools (-tags production).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/desktop/update"
	"educoder-cli/internal/localapp"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	appName = "头歌妈妈"
	// appID names the single-instance lock; it is also the macOS bundle
	// identifier.
	appID = "mom.touge.client"
	// The window's size in logical pixels, made smaller on a small screen.
	windowWidth, windowHeight = 1280, 860
	minWidth, minHeight       = 760, 560
	// paper is the page colour, shown while the page loads.
	paperR, paperG, paperB = 0xf6, 0xef, 0xe2
)

func main() {
	// Wails' updater starts this program again to swap in an update; that
	// copy does only the swap, before touching the data directory or the log.
	updater.HandleHelperMode()
	flags := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	webDir := flags.String("web", "", "界面文件目录（默认用程序内置的界面）")
	dataDir := flags.String("data", "", "数据目录（默认在用户配置目录下的 TougeMom，或用环境变量 "+dataDirEnv+" 指定）")
	if err := flags.Parse(os.Args[1:]); err != nil {
		log.Println("忽略无法识别的参数:", err)
	}
	if err := run(*webDir, chooseDataDir(*dataDir)); err != nil {
		log.Println("头歌妈妈:", err)
		os.Exit(1)
	}
}

// dataDirEnv names the data directory, like -data.
const dataDirEnv = "TOUGEMOM_DATA_DIR"

// chooseDataDir returns the directory -data names, else the one dataDirEnv
// names, else "" for the default. A directory given with -data is also put in
// the environment: the program an update restarts gets no arguments, only the
// environment (on Windows; macOS opens the new version afresh).
func chooseDataDir(flagged string) string {
	if flagged == "" {
		return strings.TrimSpace(os.Getenv(dataDirEnv))
	}
	if abs, err := filepath.Abs(flagged); err == nil {
		flagged = abs
	}
	if err := os.Setenv(dataDirEnv, flagged); err != nil {
		log.Println("无法记住数据目录:", err)
	}
	return flagged
}

func run(webDir, dataDir string) error {
	var err error
	if dataDir == "" {
		if dataDir, err = localapp.DefaultDataDir(); err != nil {
			return err
		}
	}
	logs, err := openLog(dataDir)
	if err != nil {
		log.Println("无法写入日志文件:", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	// TOUGEMOM_CLOUDBANK_URL points a development build at a test bank, or
	// turns the bank off with "off".
	opts := localapp.Options{DataDir: dataDir, CloudBankURL: os.Getenv("TOUGEMOM_CLOUDBANK_URL"), Logf: log.Printf}
	opts.StaticFS, opts.StaticDir, err = interfaceFiles(webDir)
	var icon []byte
	ownBar := false
	if err == nil {
		icon, _ = readIcon(opts.StaticFS, opts.StaticDir)
		ownBar = drawsTitleBar(opts.StaticFS, opts.StaticDir)
	}
	startErr := err

	// The service is opened once this copy holds the single-instance lock
	// (application.New takes it), so a second launch never touches the job
	// records the first one is using.
	var (
		local    *localapp.App
		service  http.Handler = http.NotFoundHandler()
		window   atomic.Pointer[application.WebviewWindow]
		quitting atomic.Bool
		asking   atomic.Bool
	)
	busy := func() bool { return local != nil && local.Busy() }
	// shutdown stops the service: answer jobs still running are recorded as
	// interrupted. Wails runs it on quitting; on Windows, closing the last
	// window instead just ends Run, so run calls it after Run as well.
	shutdown := sync.OnceFunc(func() {
		stop()
		if local != nil {
			closing, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := local.Close(closing); err != nil {
				log.Println("关闭服务出错:", err)
			}
		}
		log.Println("头歌妈妈已退出")
	})

	var app *application.App
	// askToQuit asks before quitting stops answer jobs; quitting goes ahead
	// only if the student confirms. It is a question dialog because Windows
	// shows its own button captions only for those (a TaskDialog, which needs
	// the common-controls manifest in the package; without it the buttons
	// read 是/否 and keep these meanings). The buttons clear asking: on macOS
	// the dialog is a sheet on the window and Show returns before the answer.
	askToQuit := func() {
		if !asking.CompareAndSwap(false, true) {
			return
		}
		dialog := app.Dialog.Question().
			SetTitle("还有作业正在做").
			SetMessage("退出后这些作业会暂停，下次打开头歌妈妈并登录后自动接着做，已经完成的关卡不受影响。\n\n确定要退出头歌妈妈吗？")
		if w := window.Load(); w != nil {
			dialog.AttachToWindow(w)
		}
		dialog.AddButton("退出").OnClick(func() {
			asking.Store(false)
			quitting.Store(true)
			app.Quit()
		})
		stay := dialog.AddButton("继续做作业")
		stay.OnClick(func() { asking.Store(false) })
		dialog.SetDefaultButton(stay)
		dialog.SetCancelButton(stay)
		dialog.Show()
	}
	quit := func() {
		if quitting.Load() || !busy() {
			quitting.Store(true)
			app.Quit()
			return
		}
		go askToQuit()
	}
	// askForWebView explains that the window cannot be drawn without the
	// WebView2 Runtime, offers Microsoft's installer and quits.
	askForWebView := func() {
		dialog := app.Dialog.Question().
			SetTitle("需要安装 WebView2").
			SetMessage("头歌妈妈用微软的 WebView2 显示界面，这台电脑还没有安装。\n\n点“下载 WebView2”会在浏览器里下载微软的安装程序，装好后再打开头歌妈妈。")
		download := dialog.AddButton("下载 WebView2")
		download.OnClick(func() {
			if err := app.Browser.OpenURL(webViewDownload); err != nil {
				log.Println("无法打开浏览器:", err)
			}
		})
		leave := dialog.AddButton("退出")
		dialog.SetDefaultButton(download)
		dialog.SetCancelButton(leave)
		dialog.Show()
		quitting.Store(true)
		app.Quit()
	}

	app = application.New(application.Options{
		Name:        appName,
		Description: "版本 " + buildinfo.Current() + "\n帮你完成头歌课程作业的开源工具",
		Icon:        icon,
		Logger:      slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo})),
		LogLevel:    slog.LevelInfo,
		Assets: application.AssetOptions{
			Handler:        http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { service.ServeHTTP(w, r) }),
			DisableLogging: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			// A second launch brings this window forward instead.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if w := window.Load(); w != nil {
					if w.IsMinimised() {
						w.UnMinimise()
					}
					w.Show()
					w.Focus()
				}
			},
		},
		// Quitting from the Dock or the menu, or Windows closing the last window.
		ShouldQuit: func() bool {
			if quitting.Load() || !busy() {
				return true
			}
			go askToQuit()
			return false
		},
		OnShutdown: shutdown,
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Windows: application.WindowsOptions{
			// WebView2 keeps its profile (cache, storage) with the program's other
			// local caches rather than next to the executable.
			WebviewUserDataPath:   webViewDataPath(),
			AdditionalBrowserArgs: browserArgs(),
		},
		ErrorHandler:   func(err error) { log.Println("窗口错误:", err) },
		WarningHandler: func(message string) { log.Println("窗口提醒:", message) },
		PanicHandler: func(details *application.PanicDetails) {
			log.Printf("窗口内部错误: %v\n%s", details.Error, details.StackTrace)
		},
	})
	app.Menu.SetApplicationMenu(applicationMenu(quit))

	// The in-app updater (updates.go). The installation's random number,
	// which places it in a staged rollout, comes from the service.
	var upd *updates
	if sources := updateSources(); len(sources) > 0 {
		feed := &update.Feed{Sources: sources, Keys: update.TrustedKeys(), Kind: update.Kind(runtime.GOOS, runtime.GOARCH), InstallID: func() string {
			if local != nil {
				return local.InstallID()
			}
			return ""
		}}
		if err := app.Updater.Init(updater.Config{CurrentVersion: buildinfo.Current(), Providers: []updater.Provider{feed}}); err != nil {
			log.Println("无法启用自动更新:", err)
		} else {
			upd = newUpdates(app.Updater, dataDir, buildinfo.Current(), installable, log.Printf)
			upd.allowQuit = quitting.Store
			feed.Progress = upd.progress
			opts.Updates = upd
		}
	}
	// This copy holds the single-instance lock now, so nothing it sweeps is
	// in use.
	if target, err := updateTarget(); err == nil {
		sweepUpdateLeftovers(target)
		recordInstalledVersion(buildinfo.Current())
	}

	opts.OpenURL = app.Browser.OpenURL
	if startErr == nil {
		local, startErr = localapp.Open(opts)
	}
	if startErr != nil {
		log.Println("无法启动服务:", startErr)
		service = startupFailure(startErr, dataDir)
	} else {
		service = local
		go local.Run(ctx)
		if upd != nil {
			go upd.run(ctx)
		}
		log.Printf("头歌妈妈 %s 已启动，数据目录 %s", buildinfo.Current(), dataDir)
	}

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if webViewMissing(app) {
			log.Println("这台电脑没有 WebView2 运行时，无法显示窗口")
			go askForWebView()
			return
		}
		options := application.WebviewWindowOptions{
			Name:             "main",
			Title:            appName,
			Width:            windowWidth,
			Height:           windowHeight,
			MinWidth:         minWidth,
			MinHeight:        minHeight,
			Hidden:           true,
			BackgroundColour: application.NewRGB(paperR, paperG, paperB),
			URL:              "/",
		}
		if ownBar {
			// The client interface (ui/) draws the title bar itself: the window
			// has no frame on Windows, and on macOS the traffic lights sit over
			// the page's bar.
			options.Frameless = runtime.GOOS == "windows"
			options.Mac.TitleBar = application.MacTitleBarHiddenInset
		}
		w := app.Window.NewWithOptions(options)
		// Closing the window quits, so it asks first while jobs run.
		w.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
			if quitting.Load() || !busy() {
				return
			}
			event.Cancel()
			go askToQuit()
		})
		if screen, err := w.GetScreen(); err == nil && screen != nil {
			w.SetSize(fit(windowWidth, minWidth, screen.WorkArea.Width), fit(windowHeight, minHeight, screen.WorkArea.Height))
		}
		w.Center()
		window.Store(w)
		w.Show()
	})
	err = app.Run()
	shutdown()
	return err
}

// updateSources are the addresses of the update manifest, tried in order;
// none turns the updater off. TOUGEMOM_UPDATE_URL points a build at a test
// feed, or turns updates off with "off". Without it only packages look for
// updates, and only those that carry the update keys (update/keys.go).
func updateSources() []string {
	if len(update.TrustedKeys()) == 0 {
		return nil
	}
	switch env := strings.TrimSpace(os.Getenv("TOUGEMOM_UPDATE_URL")); {
	case env == "off":
		return nil
	case env != "":
		return []string{env}
	case !packaged:
		return nil
	}
	return []string{update.ManifestURL(update.DefaultBaseURL), update.GitHubManifestURL}
}

// fit returns the size a window side should have on a screen side of avail:
// want if it leaves a margin, otherwise most of the screen, but not less than
// least unless the screen itself is smaller.
func fit(want, least, avail int) int {
	if avail <= 0 {
		return want
	}
	size := min(want, avail*92/100)
	if size < least {
		size = min(least, avail)
	}
	return size
}

// applicationMenu is the macOS menu bar in Chinese; macOS needs the Edit
// menu for the clipboard keys in the page. Windows shows no menu bar.
func applicationMenu(quit func()) *application.Menu {
	menu := application.NewMenu()
	top := menu.AddSubmenu(appName)
	addRole(top, application.About, "关于头歌妈妈")
	top.AddSeparator()
	addRole(top, application.Hide, "隐藏头歌妈妈")
	addRole(top, application.HideOthers, "隐藏其他")
	addRole(top, application.ShowAll, "全部显示")
	top.AddSeparator()
	// Not the Quit role: quitting asks first while jobs run.
	top.Add("退出头歌妈妈").SetAccelerator("CmdOrCtrl+q").OnClick(func(*application.Context) { quit() })

	edit := menu.AddSubmenu("编辑")
	addRole(edit, application.Undo, "撤销")
	addRole(edit, application.Redo, "重做")
	edit.AddSeparator()
	addRole(edit, application.Cut, "剪切")
	addRole(edit, application.Copy, "拷贝")
	addRole(edit, application.Paste, "粘贴")
	addRole(edit, application.SelectAll, "全选")

	windows := menu.AddSubmenu("窗口")
	addRole(windows, application.Minimise, "最小化")
	addRole(windows, application.Zoom, "缩放")
	windows.AddSeparator()
	addRole(windows, application.CloseWindow, "关闭窗口")
	return menu
}

// addRole adds the standard item for role, labelled in Chinese.
func addRole(menu *application.Menu, role application.Role, label string) {
	menu.AddRole(role)
	if item := menu.FindByRole(role); item != nil {
		item.SetLabel(label)
	}
}

// interfaceFiles selects the web interface: the -web directory, the copy
// built into this program, the web folder next to the program, or ../web in
// the source tree. -web also takes the client interface's build, ui/dist.
func interfaceFiles(flagValue string) (fs.FS, string, error) {
	if flagValue == "" {
		if bundled := buildinfo.WebAssets(); bundled != nil {
			return bundled, "", nil
		}
	}
	candidates := []string{}
	if flagValue != "" {
		candidates = append(candidates, flagValue)
	} else {
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "web"))
		}
		candidates = append(candidates, filepath.Join("..", "web"), "web")
	}
	for _, dir := range candidates {
		if builtInterface(os.DirFS(dir)) {
			return nil, dir, nil
		}
	}
	return nil, "", errors.New("找不到界面文件：请先在仓库根目录运行 npm run build，或用 -web 指定 web 目录")
}

// viteManifest marks the client interface's build (ui/dist), which the
// service serves as such (internal/web/static.go).
const viteManifest = ".vite/manifest.json"

// builtInterface reports whether files hold a built interface: the workbench
// (web/, compiled to dist/app.js) or the client interface's Vite build.
func builtInterface(files fs.FS) bool {
	for _, name := range []string{"dist/app.js", viteManifest} {
		if _, err := fs.Stat(files, name); err == nil {
			return true
		}
	}
	return false
}

// drawsTitleBar reports whether the interface is the client's own (ui/),
// which draws the window's title bar.
func drawsTitleBar(files fs.FS, dir string) bool {
	if files == nil {
		files = os.DirFS(dir)
	}
	_, err := fs.Stat(files, viteManifest)
	return err == nil
}

// readIcon reads the brand logo, which the About panel shows. The Vite build
// names it after its content (assets/brand-logo-<hash>.png).
func readIcon(files fs.FS, dir string) ([]byte, error) {
	if files == nil {
		files = os.DirFS(dir)
	}
	if logo, err := fs.ReadFile(files, "assets/brand-logo.png"); err == nil {
		return logo, nil
	}
	hashed, err := fs.Glob(files, "assets/brand-logo-*.png")
	if err != nil || len(hashed) == 0 {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(files, hashed[0])
}

// webViewDataPath is TougeMom\WebView2 in the local (not roaming) application
// data. Empty leaves the choice to Wails.
func webViewDataPath() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "TougeMom", "WebView2")
}

// startupFailure shows why the service did not start, in place of the page.
func startupFailure(cause error, dataDir string) http.Handler {
	page := fmt.Sprintf(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>头歌妈妈</title>
<body style="margin:0;padding:48px;background:#f6efe2;color:#3a2f25;font:16px/1.7 system-ui,sans-serif">
<h1 style="font-size:22px">头歌妈妈没能启动</h1>
<p>%s</p>
<p>运行日志在数据目录的 client.log：<br><code>%s</code></p>
<p>问题还在的话，请到 https://github.com/RoseKhlifa/Touge-Mom/issues 反馈，并附上日志。</p>
</body></html>`, html.EscapeString(cause.Error()), html.EscapeString(dataDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(page))
	})
}
