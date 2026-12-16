package localapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"educoder-cli/internal/release"
)

type fakeUpdates struct {
	mu                    sync.Mutex
	auto                  []bool
	checks, downloads     int
	cancels, applies      int
	downloadErr, applyErr error
	status                UpdateStatus
}

func (f *fakeUpdates) Status() UpdateStatus { f.mu.Lock(); defer f.mu.Unlock(); return f.status }
func (f *fakeUpdates) Check()               { f.mu.Lock(); defer f.mu.Unlock(); f.checks++ }
func (f *fakeUpdates) Cancel()              { f.mu.Lock(); defer f.mu.Unlock(); f.cancels++ }
func (f *fakeUpdates) SetAuto(on bool)      { f.mu.Lock(); defer f.mu.Unlock(); f.auto = append(f.auto, on) }
func (f *fakeUpdates) Download() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads++
	return f.downloadErr
}
func (f *fakeUpdates) Apply() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applies++
	return f.applyErr
}

func openWithUpdates(t *testing.T, dir string, secrets Secrets, updates Updates) *App {
	t.Helper()
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html><div id=app></div>"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := Open(Options{DataDir: dir, StaticDir: static, Secrets: secrets, Updates: updates})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	return app
}

// The window shows the updater's state, asks it to check and to restart into
// a downloaded update, and the automatic checks are a setting kept on disk.
func TestTheWindowDrivesTheUpdater(t *testing.T) {
	dir, secrets := t.TempDir(), NewMemorySecrets()
	updates := &fakeUpdates{status: UpdateStatus{State: "ready", Current: "0.1.203", Version: "0.1.210", Notes: "## 新功能", ReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.210"}}
	app := openWithUpdates(t, dir, secrets, updates)
	if !slices.Equal(updates.auto, []bool{true}) {
		t.Fatalf("automatic checks start %v", updates.auto)
	}
	view := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if !view.AutoUpdate || view.Update == nil || view.Update.State != "ready" || view.Update.Version != "0.1.210" {
		t.Fatalf("view %+v", view.Update)
	}
	r := call(t, app, http.MethodGet, "/api/local/update", "", nil)
	var status UpdateStatus
	if err := json.Unmarshal(r.Data, &status); r.Status != http.StatusOK || err != nil || status.ReleasePage == "" {
		t.Fatalf("status %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodPost, "/api/local/update/check", "{}", nil); r.Status != http.StatusAccepted || updates.checks != 1 {
		t.Fatalf("check %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodPost, "/api/local/update/download", "{}", nil); r.Status != http.StatusAccepted || updates.downloads != 1 {
		t.Fatalf("download %d %s", r.Status, r.Body)
	}
	updates.downloadErr = errors.New("没有可以下载的新版本，请先检查更新")
	if r := call(t, app, http.MethodPost, "/api/local/update/download", "{}", nil); r.Status != http.StatusConflict {
		t.Fatalf("download with nothing found %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodPost, "/api/local/update/cancel", "{}", nil); r.Status != http.StatusOK || updates.cancels != 1 {
		t.Fatalf("cancel %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodGet, "/api/local/update/download", "", nil); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("GET download %d", r.Status)
	}
	if r := call(t, app, http.MethodPost, "/api/local/update/apply", "{}", nil); r.Status != http.StatusAccepted || updates.applies != 1 {
		t.Fatalf("apply %d %s", r.Status, r.Body)
	}
	updates.applyErr = errors.New("还没有下载好的更新")
	if r := call(t, app, http.MethodPost, "/api/local/update/apply", "{}", nil); r.Status != http.StatusConflict {
		t.Fatalf("apply before ready %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodGet, "/api/local/update/apply", "", nil); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("GET apply %d", r.Status)
	}

	off := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"auto_update":false}`, nil))
	if off.AutoUpdate || !slices.Equal(updates.auto, []bool{true, false}) {
		t.Fatalf("turning automatic checks off: %v %v", off.AutoUpdate, updates.auto)
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := &fakeUpdates{}
	reopened := openWithUpdates(t, dir, secrets, again)
	if !slices.Equal(again.auto, []bool{false}) || settingsOf(t, call(t, reopened, http.MethodGet, "/api/local/settings", "", nil)).AutoUpdate {
		t.Fatalf("the setting did not survive a restart: %v", again.auto)
	}
}

// The window reads the version history built into the program, whatever the
// updater does.
func TestTheWindowReadsTheVersionHistory(t *testing.T) {
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	r := call(t, app, http.MethodGet, "/api/local/history", "", nil)
	var view historyView
	if err := json.Unmarshal(r.Data, &view); err != nil || view.Current == "" || len(view.Entries) == 0 || !slices.Equal(view.Entries, release.History()) {
		t.Fatalf("history %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodPost, "/api/local/history", "{}", nil); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("POST history %d", r.Status)
	}
}

func TestWithoutAnUpdaterTheWindowSaysSo(t *testing.T) {
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	if view := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil)); view.Update != nil {
		t.Fatalf("update %+v", view.Update)
	}
	r := call(t, app, http.MethodGet, "/api/local/update", "", nil)
	var status UpdateStatus
	if err := json.Unmarshal(r.Data, &status); err != nil || status.State != "off" || status.Current == "" {
		t.Fatalf("status %s", r.Body)
	}
	for _, path := range []string{"/api/local/update/check", "/api/local/update/download", "/api/local/update/cancel"} {
		if r := call(t, app, http.MethodPost, path, "{}", nil); r.Status != http.StatusConflict {
			t.Fatalf("%s without an updater %d", path, r.Status)
		}
	}
}
