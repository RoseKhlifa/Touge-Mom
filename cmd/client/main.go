// Command client runs 头歌妈妈 on this computer: the single-user service on
// 127.0.0.1, shown in its own window (WebView2 on Windows, WKWebView on
// macOS) or, where no window is available, in the default browser.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/internal/localapp"
)

const (
	defaultAddr = "127.0.0.1:11455"
	appTitle    = "头歌妈妈"
	// The window's logical size; each platform keeps it inside the screen.
	windowWidth, windowHeight = 1280, 860
	minWidth, minHeight       = 760, 560
)

// errNoWindow means this computer cannot show the client's own window; the
// client falls back to the default browser.
var errNoWindow = errors.New("no native window")

func main() {
	if err := run(); err != nil {
		log.Println("头歌妈妈:", err)
		alert("头歌妈妈遇到了问题", err.Error())
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", defaultAddr, "本机监听地址")
	webDir := flag.String("web", "", "界面文件目录（默认用程序内置的界面，或程序旁边的 web 目录）")
	dataDir := flag.String("data", "", "数据目录（默认在用户配置目录下的 TougeMom）")
	ui := flag.String("ui", "window", "界面：window 独立窗口，browser 默认浏览器，none 只启动服务")
	flag.Parse()
	if *ui != "window" && *ui != "browser" && *ui != "none" {
		return errors.New("-ui 只能是 window、browser 或 none")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
		return errors.New("只能监听本机地址，例如 127.0.0.1:11455")
	}
	address := "http://" + *addr + "/"
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		// The port is the single-instance lock: a second launch shows the copy
		// that is already running instead of starting another job system.
		if alreadyRunning(*addr) {
			fmt.Println("头歌妈妈已经在运行：", address)
			if *ui == "none" || focusWindow() {
				return nil
			}
			return openURL(address)
		}
		return fmt.Errorf("端口 %s 被其他程序占用，请关闭占用它的程序后再打开头歌妈妈", *addr)
	}
	if *dataDir == "" {
		if *dataDir, err = localapp.DefaultDataDir(); err != nil {
			listener.Close()
			return err
		}
	}
	if err := openLog(*dataDir); err != nil {
		log.Println("无法写入日志文件:", err)
	}
	opts := localapp.Options{DataDir: *dataDir, Addr: *addr, OpenURL: openURL}
	if opts.StaticFS, opts.StaticDir, err = interfaceFiles(*webDir); err != nil {
		listener.Close()
		return err
	}
	app, err := localapp.Open(opts)
	if err != nil {
		listener.Close()
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.Run(ctx)
	server := &http.Server{Handler: app, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	log.Printf("头歌妈妈 %s 已启动：%s", buildinfo.Current(), address)
	// A signal (Ctrl+C in a terminal, or a request to end the program) closes
	// the window without asking; the service then shuts down in order.
	go func() {
		<-ctx.Done()
		closeWindow()
	}()

	switch *ui {
	case "window":
		err = showWindow(address, app.Busy)
		if errors.Is(err, errNoWindow) {
			log.Println("没有可用的独立窗口，改用浏览器:", err)
			err = useBrowser(ctx, address, app.Busy, noWindowNote(err))
		}
	case "browser":
		err = useBrowser(ctx, address, app.Busy, "")
	default:
		fmt.Printf("头歌妈妈 %s 已启动：%s\n按 Ctrl+C 退出。\n", buildinfo.Current(), address)
		<-ctx.Done()
	}
	select {
	case serveErr := <-serveErr:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && err == nil {
			err = serveErr
		}
	default:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
	if closeErr := app.Close(shutdown); err == nil {
		err = closeErr
	}
	log.Println("头歌妈妈已退出")
	return err
}

// useBrowser shows the service in the default browser and keeps it running
// until the student quits.
func useBrowser(ctx context.Context, address string, busy func() bool, note string) error {
	if err := openURL(address); err != nil {
		note += "请在浏览器里打开 " + address + "\n\n"
	}
	waitForQuit(ctx, address, busy, note)
	return nil
}

// interfaceFiles selects the web interface: the -web directory, the copy
// built into this program, the web folder next to the program, or ./web when
// running from the source tree.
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
		candidates = append(candidates, "web")
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "dist", "app.js")); err == nil {
			return nil, dir, nil
		}
	}
	return nil, "", errors.New("找不到界面文件：请先运行 npm run build，或用 -web 指定 web 目录")
}

// alreadyRunning reports whether 头歌妈妈 answers on addr.
func alreadyRunning(addr string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + addr + "/version")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var info struct {
		Version string `json:"version"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&info) == nil && info.Version != ""
}

// openLog also writes the log to client.log in the data directory: a window
// has no console, and a short history helps with a problem report. The file
// starts over once it passes 4 MB and stays open until the program ends, so
// an error on the way out is recorded too.
func openLog(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := filepath.Join(dir, "client.log")
	if info, err := os.Stat(name); err == nil && info.Size() > 4<<20 {
		_ = os.Rename(name, name+".1")
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	log.SetOutput(everyWriter{file, os.Stderr})
	return nil
}

// everyWriter writes to each writer whatever the others do: a windowed
// program on Windows has no usable stderr.
type everyWriter []io.Writer

func (writers everyWriter) Write(p []byte) (int, error) {
	for _, w := range writers {
		_, _ = w.Write(p)
	}
	return len(p), nil
}
