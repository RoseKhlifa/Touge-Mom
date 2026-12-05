// Command client runs 头歌妈妈 on this computer: the single-user service on
// 127.0.0.1, opened in the default browser. The desktop window build will wrap
// the same service.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/internal/localapp"
)

const defaultAddr = "127.0.0.1:11455"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "头歌妈妈:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", defaultAddr, "本机监听地址")
	webDir := flag.String("web", "", "界面文件目录（默认找程序旁边的 web 目录）")
	dataDir := flag.String("data", "", "数据目录（默认在用户配置目录下的 TougeMom）")
	noBrowser := flag.Bool("no-browser", false, "启动后不自动打开浏览器")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
		return errors.New("只能监听本机地址，例如 127.0.0.1:11455")
	}
	address := "http://" + *addr + "/"
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		// The port is the single-instance lock: a second launch opens the copy
		// that is already running instead of starting another job system.
		if alreadyRunning(*addr) {
			fmt.Println("头歌妈妈已经在运行：", address)
			if *noBrowser {
				return nil
			}
			return openBrowser(address)
		}
		return fmt.Errorf("端口 %s 被其他程序占用", *addr)
	}
	static, err := findWebDir(*webDir)
	if err != nil {
		listener.Close()
		return err
	}
	app, err := localapp.Open(localapp.Options{DataDir: *dataDir, StaticDir: static, Addr: *addr})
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
	fmt.Printf("头歌妈妈 %s 已启动：%s\n关闭这个窗口即可退出。\n", buildinfo.Current(), address)
	if !*noBrowser {
		if err := openBrowser(address); err != nil {
			fmt.Println("请手动在浏览器打开：", address)
		}
	}
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
	return app.Close(shutdown)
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

// findWebDir returns the interface directory: the -web flag, the web folder
// next to the program, or ./web when running from the source tree.
func findWebDir(flagValue string) (string, error) {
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
			return dir, nil
		}
	}
	return "", errors.New("找不到界面文件：请先运行 npm run build，或用 -web 指定 web 目录")
}

func openBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	return cmd.Start()
}
