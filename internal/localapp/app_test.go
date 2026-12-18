package localapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/cloudbank"
)

// testHost is the host Wails gives the window on Windows; on macOS the page
// is wails://localhost.
const testHost = "wails.localhost"

func openTest(t *testing.T, dir string, secrets Secrets) *App {
	t.Helper()
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html><div id=app></div>"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := Open(Options{DataDir: dir, StaticDir: static, Secrets: secrets})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	return app
}

type response struct {
	Status int
	Data   json.RawMessage
	Error  *apiError
	Body   string
}

func call(t *testing.T, app *App, method, path, body string, headers map[string]string) response {
	t.Helper()
	req := httptest.NewRequest(method, "http://"+testHost+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	out := response{Status: rec.Code, Body: rec.Body.String()}
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error *apiError       `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	out.Data, out.Error = env.Data, env.Error
	return out
}

func settingsOf(t *testing.T, r response) settingsView {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("status=%d body=%s", r.Status, r.Body)
	}
	var v settingsView
	if err := json.Unmarshal(r.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestModelKeyLivesInSecretsAndSurvivesRestart(t *testing.T) {
	dir, secrets := t.TempDir(), NewMemorySecrets()
	app := openTest(t, dir, secrets)
	first := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if first.Mode != "local" || first.Model.Configured || !first.UploadAnswers || first.FirstRunAcknowledged || first.SecretStore != "memory" || first.DataDir != dir {
		t.Fatalf("defaults=%+v", first)
	}
	const key = "sk-test-0123456789abcdef"
	saved := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"api_key":" `+key+` ","upload_answers":false,"first_run_acknowledged":true}`, nil))
	if !saved.Model.Configured || saved.Model.KeyHint != "sk-…cdef" || saved.UploadAnswers || !saved.FirstRunAcknowledged || !app.runtime.ModelConfigured() {
		t.Fatalf("saved=%+v configured=%v", saved, app.runtime.ModelConfigured())
	}
	if strings.Contains(call(t, app, http.MethodGet, "/api/local/settings", "", nil).Body, key) {
		t.Fatal("the settings page received the whole key")
	}
	if value, _ := secrets.Get(modelKeySecret); value != key {
		t.Fatalf("secret=%q", value)
	}
	raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil || strings.Contains(string(raw), key) || strings.Contains(string(raw), "0123456789") {
		t.Fatalf("settings file holds the key or is missing: %s %v", raw, err)
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	again := openTest(t, dir, secrets)
	restored := settingsOf(t, call(t, again, http.MethodGet, "/api/local/settings", "", nil))
	if !restored.Model.Configured || restored.UploadAnswers || !restored.FirstRunAcknowledged || !again.runtime.ModelConfigured() {
		t.Fatalf("restored=%+v", restored)
	}
	cleared := settingsOf(t, call(t, again, http.MethodPost, "/api/local/settings", `{"clear_api_key":true}`, nil))
	if cleared.Model.Configured || again.runtime.ModelConfigured() {
		t.Fatalf("cleared=%+v", cleared)
	}
	if value, _ := secrets.Get(modelKeySecret); value != "" {
		t.Fatal("the key stayed in the keychain")
	}
}

func TestBackgroundChoicesWhereTheProgramWorksInTheBackground(t *testing.T) {
	dir, secrets := t.TempDir(), NewMemorySecrets()
	plain := openTest(t, dir, secrets)
	if view := settingsOf(t, call(t, plain, http.MethodPost, "/api/local/settings", `{"notify":false}`, nil)); view.Background != nil {
		t.Fatalf("offered without a background: %+v", view.Background)
	}
	if got := plain.Background(); !got.Notify || !got.KeepAwake || !got.CloseToTray {
		t.Fatalf("changed without a background: %+v", got)
	}
	if err := plain.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	muted := false
	open := func() *App {
		t.Helper()
		app, err := Open(Options{DataDir: dir, StaticDir: t.TempDir(), Secrets: secrets, Background: true, NoticesOff: func() bool { return muted }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Close(context.Background()) })
		return app
	}
	app := open()
	first := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if first.Background == nil || *first.Background != (backgroundView{Notify: true, KeepAwake: true, CloseToTray: true}) {
		t.Fatalf("defaults=%+v", first.Background)
	}
	saved := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"notify":false,"keep_awake":false}`, nil))
	if *saved.Background != (backgroundView{CloseToTray: true}) || app.Background() != (Background{CloseToTray: true}) {
		t.Fatalf("saved=%+v now=%+v", saved.Background, app.Background())
	}
	if !app.CloseQuestionDue() || !app.CloseQuestionDue() {
		t.Fatal("the close question is due until answered")
	}
	app.AnswerClose(false)
	muted = true
	view := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if *view.Background != (backgroundView{NoticesOff: true}) || app.Background() != (Background{}) {
		t.Fatalf("after quitting instead=%+v now=%+v", view.Background, app.Background())
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	again := open()
	if again.Background() != (Background{}) || again.CloseQuestionDue() {
		t.Fatalf("after a restart: %+v", again.Background())
	}
	again.AnswerClose(true)
	if again.Background() != (Background{CloseToTray: true}) || again.CloseQuestionDue() {
		t.Fatalf("back to the tray: %+v", again.Background())
	}
}

// slowKeychain keeps reads of the key that seals the saved accounts waiting
// until let is closed.
type slowKeychain struct {
	testKeychain
	once         sync.Once
	reading, let chan struct{}
}

func (k *slowKeychain) Get(name string) (string, error) {
	if name == loginKeySecret {
		k.once.Do(func() { close(k.reading) })
		<-k.let
	}
	return k.testKeychain.Get(name)
}

// The settings page reads the saved accounts and the spending after the
// settings' lock: while it waits on a slow keychain, a settings change is
// saved and the window still learns what closing it does.
func TestASlowSettingsPageHoldsUpNothingElse(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, accountsFile), []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	keychain := &slowKeychain{testKeychain: newTestKeychain(), reading: make(chan struct{}), let: make(chan struct{})}
	var once sync.Once
	let := func() { once.Do(func() { close(keychain.let) }) }
	defer let()
	app, err := Open(Options{DataDir: dir, StaticDir: t.TempDir(), Secrets: keychain, Background: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	page := make(chan response, 1)
	go func() { page <- call(t, app, http.MethodGet, "/api/local/settings", "", nil) }()
	<-keychain.reading

	// The change answers with the settings page, which waits too; what it
	// changed applies at once.
	saved := make(chan response, 1)
	go func() { saved <- call(t, app, http.MethodPost, "/api/local/settings", `{"notify":false}`, nil) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		choices := make(chan Background, 1)
		go func() { choices <- app.Background() }()
		select {
		case got := <-choices:
			if !got.Notify && got.CloseToTray {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the change was not saved: %+v", got)
			}
			time.Sleep(10 * time.Millisecond)
			continue
		case <-time.After(time.Until(deadline)):
			t.Fatal("the window waited for the settings page")
		}
		break
	}
	let()
	if view := settingsOf(t, <-page); view.Background == nil {
		t.Fatalf("page %+v", view)
	}
	if view := settingsOf(t, <-saved); view.Background == nil || view.Background.Notify {
		t.Fatalf("saved %+v", view.Background)
	}
}

func TestSettingsRejectBadInput(t *testing.T) {
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	for name, body := range map[string]string{
		"short key":          `{"api_key":"short"}`,
		"key with space":     `{"api_key":"sk-abc def-123"}`,
		"key and clear":      `{"api_key":"sk-0123456789","clear_api_key":true}`,
		"plain http":         `{"model_base_url":"http://api.example.com"}`,
		"credentials in url": `{"model_base_url":"https://user:pw@api.example.com"}`,
		"query in url":       `{"model_base_url":"https://api.example.com/?x=1"}`,
		"unknown field":      `{"owner":"other"}`,
		"two objects":        `{}{}`,
	} {
		if r := call(t, app, http.MethodPost, "/api/local/settings", body, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s", name, r.Status, r.Body)
		}
	}
	for base, want := range map[string]string{"https://api.deepseek.com": "https://api.deepseek.com", "http://127.0.0.1:8000/v1": "http://127.0.0.1:8000/v1", "http://localhost:11434": "http://localhost:11434/v1"} {
		r := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model_base_url":"`+base+`/","model":"qwen3-coder"}`, nil))
		if r.Model.BaseURL != want {
			t.Errorf("base=%q want %q", r.Model.BaseURL, want)
		}
	}
}

func TestWindowRefusesOtherOrigins(t *testing.T) {
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	for _, path := range []string{"/api/local/settings", "/api/auth/logout"} {
		if r := call(t, app, http.MethodPost, path, `{"upload_answers":false}`, map[string]string{"Origin": "https://evil.example"}); r.Status != http.StatusForbidden || r.Error == nil || r.Error.Code != "ORIGIN_NOT_ALLOWED" {
			t.Fatalf("%s from another origin: %d %s", path, r.Status, r.Body)
		}
	}
	if r := call(t, app, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, map[string]string{"Origin": "http://localhost"}); r.Status != http.StatusForbidden {
		t.Fatalf("another host: %d", r.Status)
	}
	if r := call(t, app, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, map[string]string{"Sec-Fetch-Site": "cross-site"}); r.Status != http.StatusForbidden {
		t.Fatalf("cross site: %d", r.Status)
	}
	if r := call(t, app, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); r.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", r.Status)
	}
	if r := call(t, app, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, map[string]string{"Origin": "http://" + testHost}); r.Status != http.StatusOK {
		t.Fatalf("window on Windows: %d %s", r.Status, r.Body)
	}
	if settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil)).UploadAnswers {
		t.Fatal("the window's update was not applied")
	}
	// On macOS the page is wails://localhost, which the service alone would
	// refuse as an origin.
	mac := map[string]string{"Origin": "wails://localhost", "Host": "localhost"}
	if r := call(t, app, http.MethodPost, "/api/local/settings", `{"upload_answers":true}`, mac); r.Status != http.StatusOK {
		t.Fatalf("window on macOS: %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodPost, "/api/auth/logout", `{}`, mac); r.Status != http.StatusOK {
		t.Fatalf("service API from the macOS window: %d %s", r.Status, r.Body)
	}
}

func TestModelTestReadsTheBalance(t *testing.T) {
	status, body := http.StatusOK, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"9.50","granted_balance":"0.00","topped_up_balance":"9.50"}]}`
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/user/balance" || r.Header.Get("Authorization") != "Bearer sk-test-0123456789" {
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer provider.Close()
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	result := func() modelTestResult {
		r := call(t, app, http.MethodPost, "/api/local/model-test", `{}`, nil)
		var out modelTestResult
		if r.Status != http.StatusOK || json.Unmarshal(r.Data, &out) != nil {
			t.Fatalf("status=%d body=%s", r.Status, r.Body)
		}
		return out
	}
	if got := result(); got.OK || got.Error != "not_configured" {
		t.Fatalf("without key: %+v", got)
	}
	settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"api_key":"sk-test-0123456789","model_base_url":"`+provider.URL+`","model":"deepseek-v4-pro"}`, nil))
	if got := result(); !got.OK || len(got.Balances) != 1 || got.Balances[0].Total != "9.50" || got.Balances[0].Currency != "CNY" {
		t.Fatalf("balance: %+v", got)
	}
	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	if got := result(); got.OK || got.Error != "unauthorized" {
		t.Fatalf("bad key: %+v", got)
	}
	status, body = http.StatusOK, `{"is_available":false,"balance_infos":[{"currency":"CNY","total_balance":"0.00","granted_balance":"0.00","topped_up_balance":"0.00"}]}`
	if got := result(); got.OK || got.Error != "payment_required" {
		t.Fatalf("empty balance: %+v", got)
	}
}

func TestOpenShowsOnlyHTTPSPagesInTheBrowser(t *testing.T) {
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	var opened []string
	app.openURL = func(u string) error { opened = append(opened, u); return nil }
	same := map[string]string{"Origin": "http://" + testHost}
	good := "https://www.educoder.net/classrooms/abc123/common_homework/9000001/detail?tab=1"
	if r := call(t, app, http.MethodPost, "/api/local/open", `{"url":"`+good+`"}`, same); r.Status != http.StatusOK {
		t.Fatalf("open status=%d body=%s", r.Status, r.Body)
	}
	for _, bad := range []string{
		"http://www.educoder.net/", "javascript:alert(1)", "file:///C:/Windows/system32/calc.exe",
		"https://127.0.0.1/", "https://[::1]/", "https://localhost/", "https://app.localhost/",
		"https://user:pass@www.example.com/", "https://www.educoder.net:8443/", "ms-settings:privacy",
		"https://exa mple.com/", "https://例子.cn/", "//www.educoder.net/", "",
	} {
		body, _ := json.Marshal(map[string]string{"url": bad})
		if r := call(t, app, http.MethodPost, "/api/local/open", string(body), same); r.Status != http.StatusBadRequest {
			t.Errorf("%q status=%d body=%s", bad, r.Status, r.Body)
		}
	}
	if r := call(t, app, http.MethodPost, "/api/local/open", `{"url":"https://github.com/"}`, map[string]string{"Origin": "https://evil.example"}); r.Status != http.StatusForbidden {
		t.Fatalf("cross-origin open status=%d", r.Status)
	}
	if r := call(t, app, http.MethodGet, "/api/local/open", "", nil); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("GET open status=%d", r.Status)
	}
	if len(opened) != 1 || opened[0] != good {
		t.Fatalf("opened=%q", opened)
	}
	app.openURL = func(string) error { return fmt.Errorf("no browser") }
	if r := call(t, app, http.MethodPost, "/api/local/open", `{"url":"https://github.com/"}`, same); r.Status != http.StatusInternalServerError || r.Error == nil || r.Error.Code != "OPEN_FAILED" {
		t.Fatalf("failed open status=%d body=%s", r.Status, r.Body)
	}
}

func TestInstallationNumberIsKeptAndTheCloudBankShown(t *testing.T) {
	dir := t.TempDir()
	app := openTest(t, dir, NewMemorySecrets())
	view := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if view.Cloud == nil || !view.Cloud.Reachable || view.Cloud.TooOld || view.Cloud.Pending != 0 {
		t.Fatalf("cloud = %+v", view.Cloud)
	}
	first := app.settings.InstallID
	if !cloudbank.ValidInstallID(first) || !app.sharing.Load() {
		t.Fatalf("install %q, sharing %v", first, app.sharing.Load())
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := openTest(t, dir, NewMemorySecrets())
	if again.settings.InstallID != first {
		t.Fatalf("the installation number changed: %q -> %q", first, again.settings.InstallID)
	}
	if off := settingsOf(t, call(t, again, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, nil)); off.UploadAnswers || again.sharing.Load() {
		t.Fatal("turning sharing off did not reach the bank")
	}

	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	without, err := Open(Options{DataDir: t.TempDir(), StaticDir: static, Secrets: NewMemorySecrets(), CloudBankURL: "off"})
	if err != nil {
		t.Fatal(err)
	}
	defer without.Close(context.Background())
	if view := settingsOf(t, call(t, without, http.MethodGet, "/api/local/settings", "", nil)); view.Cloud != nil {
		t.Fatalf("a client without the bank shows %+v", view.Cloud)
	}
	if _, err := Open(Options{DataDir: t.TempDir(), StaticDir: static, Secrets: NewMemorySecrets(), CloudBankURL: "http://api.touge.mom"}); err == nil {
		t.Fatal("accepted a bank over plain http")
	}
}

// A service other than DeepSeek's needs a model: saving it without one is
// refused, and settings an earlier version saved that way are shown as not
// set up, so work waits instead of sending DeepSeek's model names to a
// service that refuses them.
func TestAnotherServiceNeedsAModel(t *testing.T) {
	dir := t.TempDir()
	app := openTest(t, dir, NewMemorySecrets())
	settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"api_key":"sk-relay-0123456789"}`, nil))
	for name, body := range map[string]string{
		"address without model": `{"model_base_url":"https://relay.example.org/v1"}`,
		"model cleared":         `{"model_base_url":"https://relay.example.org/v1","model":""}`,
	} {
		r := call(t, app, http.MethodPost, "/api/local/settings", body, nil)
		if r.Status != http.StatusBadRequest || !strings.Contains(r.Body, "MODEL_REQUIRED") {
			t.Fatalf("%s: status=%d body=%s", name, r.Status, r.Body)
		}
	}
	v := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model_base_url":"https://relay.example.org/v1","model":"qwen3-coder"}`, nil))
	if !v.Model.Configured || v.Model.NeedsModel || v.Model.Model != "qwen3-coder" {
		t.Fatalf("with a model: %+v", v.Model)
	}
	// DeepSeek's address leaves the model to the client.
	v = settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model_base_url":"","model":""}`, nil))
	if !v.Model.Configured || v.Model.NeedsModel {
		t.Fatalf("DeepSeek: %+v", v.Model)
	}

	// Settings an earlier version saved without a model.
	if err := saveSettings(dir, settings{ModelBaseURL: "https://relay.example.org/v1", QuestionSpendLimitFen: 50}); err != nil {
		t.Fatal(err)
	}
	secrets := NewMemorySecrets()
	if err := secrets.Set(modelKeySecret, "sk-relay-0123456789"); err != nil {
		t.Fatal(err)
	}
	old := openTest(t, dir, secrets)
	v = settingsOf(t, call(t, old, http.MethodGet, "/api/local/settings", "", nil))
	if v.Model.Configured || !v.Model.NeedsModel || v.Model.KeyHint == "" {
		t.Fatalf("old settings: %+v", v.Model)
	}
	if old.runtime.ModelConfigured() {
		t.Fatal("work would send DeepSeek's model names to another service")
	}
	r := call(t, old, http.MethodPost, "/api/local/model-test", `{}`, nil)
	if !strings.Contains(r.Body, "model_required") {
		t.Fatalf("model test: %s", r.Body)
	}
	// Other settings can still be changed; choosing the model completes it.
	settingsOf(t, call(t, old, http.MethodPost, "/api/local/settings", `{"upload_answers":false}`, nil))
	v = settingsOf(t, call(t, old, http.MethodPost, "/api/local/settings", `{"model":"qwen3-coder"}`, nil))
	if !v.Model.Configured || v.Model.NeedsModel || !old.runtime.ModelConfigured() {
		t.Fatalf("model chosen: %+v", v.Model)
	}
}
