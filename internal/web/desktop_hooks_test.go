//go:build !hosted

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
)

// The desktop client learns who signs in (to keep their names out of shared
// answers) and can refuse new jobs when the shared bank says the client is
// too old.
func TestDesktopClientHooksSeeLoginsAndGateJobs(t *testing.T) {
	for _, name := range []string{"DEEPSEEK_API_KEY_FILE", "DEEPSEEK_API_KEY", "DEEPSEEK_BASE_URL"} {
		t.Setenv(name, "")
	}
	fake := &fakeClient{user: educoder.User{UserID: 4567890, Login: "student01", RealName: "学生甲", Identity: "student"}}
	cfg := DefaultConfig()
	cfg.StaticDir, cfg.DataDir, cfg.WebOrigin = "", t.TempDir(), "http://frontend.test"
	var mu sync.Mutex
	var logins []educoder.User
	cfg.OnLogin = func(client EducoderClient, user educoder.User) {
		mu.Lock()
		defer mu.Unlock()
		if client != fake {
			t.Error("the hook got another client")
		}
		logins = append(logins, user)
	}
	var tooOld atomic.Bool
	cfg.JobGate = func() error {
		if tooOld.Load() {
			return errors.New("这个版本的客户端太旧了，请先更新到 0.2.0 或更新的版本再做题")
		}
		return nil
	}
	runtime, err := NewJobRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = runtime.Close(ctx)
	}()
	server := NewServerWithFactory(cfg, func(string) EducoderClient { return fake })
	server.AttachJobs(runtime)
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if r := doJSON(t, client, http.MethodPost, ts.URL+"/api/auth/login", `{"login":"student01","password":"secret"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("login = %d %s", r.StatusCode, r.Body)
	}
	mu.Lock()
	if len(logins) != 1 || logins[0].Login != "student01" || logins[0].RealName != "学生甲" {
		t.Fatalf("logins = %+v", logins)
	}
	mu.Unlock()
	tooOld.Store(true)
	refused := doJSON(t, client, http.MethodPost, ts.URL+"/api/jobs", `{"mode":"submit","scope":"homework","course":"COURSE1","homework_id":42}`)
	if refused.StatusCode != http.StatusUpgradeRequired || !strings.Contains(refused.Body, "CLIENT_TOO_OLD") || !strings.Contains(refused.Body, "0.2.0") {
		t.Fatalf("too old = %d %s", refused.StatusCode, refused.Body)
	}
	if list, err := runtime.manager.List(context.Background(), "", 10); err == nil && len(list) != 0 {
		t.Fatalf("a refused job was queued: %+v", list)
	}
}
