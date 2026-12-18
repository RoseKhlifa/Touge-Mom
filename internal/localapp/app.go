// Package localapp is the single-user service of the open-source desktop
// client: the default build of internal/web, with the job system and the
// question bank in the student's own data directory, and the model key the
// student enters in the settings page, kept in the system keychain. It serves
// the client's own window in process; nothing listens on the network.
package localapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/internal/answer"
	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/cloudsync"
	"educoder-cli/internal/release"
	"educoder-cli/internal/web"
)

// Options configures a local service.
type Options struct {
	// DataDir holds the job records, question bank and settings. Empty selects
	// DefaultDataDir.
	DataDir string
	// StaticDir holds the web interface.
	StaticDir string
	// StaticFS, when set, replaces StaticDir: the packaged client embeds the
	// interface.
	StaticFS fs.FS
	// OpenURL shows an outside web page in the system browser; the window
	// shows only this service.
	OpenURL func(string) error
	// Secrets stores the model key. Nil selects the system keychain.
	Secrets Secrets
	// CloudBankURL is the shared answer bank; empty selects
	// cloudbank.DefaultBaseURL, "off" runs without it.
	CloudBankURL string
	// EducoderURL is the Educoder service; empty selects
	// educoder.DefaultBaseURL.
	EducoderURL string
	// Logf records background problems; nil discards them.
	Logf func(format string, args ...any)
	// Updates is the desktop program's updater; nil where the program does
	// not update itself.
	Updates Updates
	// Background is set where the program goes on working with its window
	// closed: it sits in the tray, sends system notifications and keeps the
	// computer awake while jobs run. The settings page then offers these
	// choices (App.Background).
	Background bool
	// JobFinished learns each answer job that ended in a way the student
	// should hear about, on a goroutine of its own.
	JobFinished func(web.JobNotice)
	// NoticesOff reports whether the computer keeps the program's
	// notifications from showing, which the settings page then says; nil
	// where the program cannot tell.
	NoticesOff func() bool
}

// DefaultDataDir is TougeMom in the user's configuration directory:
// %AppData% on Windows, ~/Library/Application Support on macOS, ~/.config on
// Linux.
func DefaultDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "TougeMom"), nil
}

const modelKeySecret = "model-api-key"

// App is one running local service.
type App struct {
	server      *web.Server
	runtime     *web.JobRuntime
	window      *window
	secrets     Secrets
	dir         string
	openURL     func(string) error
	educoderURL string
	logf        func(format string, args ...any)
	// life ends when the App closes.
	life context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	settings settings
	modelKey string

	// cloud is the shared answer bank; nil when it is turned off.
	cloud   *cloudsync.Sync
	sharing atomic.Bool

	// login is the list of saved accounts (accounts.go).
	login loginState

	// updates is the desktop program's updater; nil without one.
	updates Updates
	// background is Options.Background.
	background bool
	// noticesOff is Options.NoticesOff.
	noticesOff func() bool
}

// Open starts the job system in the data directory and applies the saved
// model key.
func Open(opts Options) (*App, error) {
	dir := opts.DataDir
	if dir == "" {
		var err error
		if dir, err = DefaultDataDir(); err != nil {
			return nil, errors.New("找不到用户数据目录")
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errors.New("无法创建数据目录")
	}
	secrets := opts.Secrets
	if secrets == nil {
		secrets = SystemSecrets()
	}
	saved, err := loadSettings(dir)
	if err != nil {
		return nil, err
	}
	key, err := secrets.Get(modelKeySecret)
	if err != nil {
		return nil, errors.New("读取钥匙串失败")
	}
	if saved.InstallID == "" {
		saved.InstallID = cloudbank.NewInstallID()
		if err := saveSettings(dir, saved); err != nil {
			return nil, errors.New("保存设置失败")
		}
	}
	app := &App{secrets: secrets, dir: dir, openURL: opts.OpenURL, settings: saved, modelKey: key, logf: opts.Logf, updates: opts.Updates, background: opts.Background, noticesOff: opts.NoticesOff}
	if app.logf == nil {
		app.logf = func(string, ...any) {}
	}
	app.sharing.Store(!saved.UploadAnswersOff)
	if app.updates != nil {
		app.updates.SetAuto(!saved.AutoUpdateOff)
	}
	if app.cloud, err = openCloud(opts, dir, saved.InstallID, app.sharing.Load); err != nil {
		return nil, err
	}
	cfg := web.DefaultConfig()
	cfg.StaticDir = opts.StaticDir
	cfg.StaticFS = opts.StaticFS
	cfg.DataDir = dir
	if opts.EducoderURL != "" {
		cfg.APIBaseURL = opts.EducoderURL
	}
	app.educoderURL = strings.TrimRight(cfg.APIBaseURL, "/")
	// The window holds the session for as long as the client runs, so jobs
	// Educoder refused are retried overnight too; after a restart the
	// remembered sign-in opens a new one. How long the sign-in itself lasts
	// is Educoder's decision.
	cfg.SessionTTL = 30 * 24 * time.Hour
	// One student on one computer: a few jobs at a time are plenty and keep
	// the student's own Educoder account and model key within sane limits.
	cfg.JobWorkers, cfg.JobQueueSize, cfg.JobPerOwner, cfg.JobPerOwnerRunning = 4, 64, 16, 2
	cfg.ModelConcurrency, cfg.HomeworkParallelism, cfg.CollectionWorkers = 4, 2, 1
	cfg.ModelBaseURL = saved.ModelBaseURL
	cfg.TrustedProxies = []netip.Prefix{}
	if app.cloud != nil {
		cfg.Shared, cfg.JobGate = app.cloud, app.cloud.Gate
	}
	cfg.OnLogin = app.signedIn
	// Jobs that quitting stopped carry on after the account's next sign-in,
	// which an account that signs in by itself makes at start.
	cfg.ResumeStoppedJobs = true
	// The student's spending limits (spending.go) govern the model's cost.
	cfg.SpendLimits = true
	cfg.JobFinished = opts.JobFinished
	runtime, err := web.NewJobRuntime(cfg)
	if err != nil {
		app.closeCloud()
		return nil, err
	}
	runtime.SetSpendLimits(fenToMicroUSD(saved.QuestionSpendLimitFen), fenToMicroUSD(saved.MonthSpendLimitFen))
	// Only the key in the keychain counts; an environment variable does not.
	if err := runtime.SetModel(runtimeModel(key, saved)); err != nil {
		_ = runtime.Close(context.Background())
		app.closeCloud()
		return nil, err
	}
	server := web.NewServer(cfg)
	server.AttachJobs(runtime)
	app.server, app.runtime = server, runtime
	app.window = newWindow(http.HandlerFunc(app.route))
	app.life, app.stop = context.WithCancel(context.Background())
	return app, nil
}

// openCloud connects to the shared answer bank. Its outbox lives in the data
// directory, so results not yet shared survive a restart.
func openCloud(opts Options, dir, install string, sharing func() bool) (*cloudsync.Sync, error) {
	base := strings.TrimSpace(opts.CloudBankURL)
	if strings.EqualFold(base, "off") {
		return nil, nil
	}
	if base == "" {
		base = cloudbank.DefaultBaseURL
	}
	client, err := cloudbank.New(base, buildinfo.Current(), install, nil)
	if err != nil {
		return nil, errors.New("云端题库地址无效")
	}
	cloud, err := cloudsync.Open(cloudsync.Options{Client: client, Version: buildinfo.Current(), Path: filepath.Join(dir, "cloudsync.sqlite"), Sharing: sharing, Logf: opts.Logf})
	if err != nil {
		return nil, errors.New("打开云端题库的待分享记录失败")
	}
	return cloud, nil
}

func (a *App) closeCloud() {
	if a.cloud != nil {
		_ = a.cloud.Close()
	}
}

// Run performs the periodic work of the service until ctx ends: the last
// account signs in by itself if it does, expired sessions are dropped, the
// sign-in's renewed cookies are kept and jobs Educoder refused are retried.
func (a *App) Run(ctx context.Context) {
	if a.cloud != nil {
		go a.cloud.Run(ctx)
	}
	// The window's page asks for the outcome (POST /api/local/resume); the
	// attempt starts now so that it is under way, or done, by then.
	go a.resume(ctx)
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	retry := time.NewTicker(30 * time.Second)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			a.server.Store().Sweep()
			a.saveLogin()
		case <-retry.C:
			tick, cancel := context.WithTimeout(ctx, 20*time.Second)
			a.server.AutoRetryTick(tick)
			cancel()
		}
	}
}

// Close stops the job system; running jobs are recorded as interrupted.
// Results not yet shared stay in the outbox for the next start, and the
// sign-in is kept as Educoder last renewed it.
func (a *App) Close(ctx context.Context) error {
	a.saveLogin()
	a.stop()
	err := a.runtime.Close(ctx)
	a.closeCloud()
	return err
}

// Busy reports whether answer jobs are queued or running, which quitting
// would stop.
func (a *App) Busy() bool { return a.ActiveJobs() > 0 }

// ActiveJobs counts the answer jobs queued or running.
func (a *App) ActiveJobs() int { return a.runtime.ActiveAnswers() }

// Background is the student's choices about the program's work with its
// window closed (Options.Background).
type Background struct {
	// Notify sends a system notification when a job ends.
	Notify bool
	// KeepAwake keeps the computer from sleeping while jobs run.
	KeepAwake bool
	// CloseToTray keeps the program at work in the tray when the window is
	// closed while jobs run; otherwise closing asks to quit.
	CloseToTray bool
}

// Background reads the student's current choices.
func (a *App) Background() Background {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Background{Notify: !a.settings.NotifyOff, KeepAwake: !a.settings.KeepAwakeOff, CloseToTray: !a.settings.CloseToTrayOff}
}

// CloseQuestionDue reports whether the student has yet to answer what
// closing the window while jobs run does: go on in the tray or quit.
func (a *App) CloseQuestionDue() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.settings.CloseAnswered
}

// AnswerClose records the student's answer to that question, which is then
// what closing the window does while jobs run (Background.CloseToTray). It
// applies for this run even if saving fails.
func (a *App) AnswerClose(toTray bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.settings
	next.CloseAnswered, next.CloseToTrayOff = true, !toTray
	if err := saveSettings(a.dir, next); err != nil {
		a.logf("保存设置失败: %v", err)
	}
	a.settings = next
}

// ServeHTTP answers a request of the client's window; see window.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.window.ServeHTTP(w, r) }

func (a *App) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/api/local" || strings.HasPrefix(path, "/api/local/") {
		a.handleLocal(w, r)
		return
	}
	if strings.HasPrefix(path, "/api/auth/") && path != "/api/auth/me" {
		// A sign-in or sign-out the student starts comes after a resume under
		// way, so that it has the last word.
		a.waitResume(r.Context())
		choice, signing := signInChoiceOf(r)
		client, user, signed := a.current()
		before := a.window.cookie(web.SessionCookieName)
		if path == "/api/auth/logout" && r.Method == http.MethodPost && signed {
			a.unkeep(client, user)
		}
		if signing && signed {
			a.saveLogin() // the account a sign-in would leave
		}
		a.server.ServeHTTP(w, r)
		if after := a.window.cookie(web.SessionCookieName); signing && after != "" && after != before {
			// The sign-in replaced the window's session. The service drops the
			// session the request carried, but a sign-in that waited for a
			// resume carried none.
			if before != "" {
				a.server.Store().Delete(before)
			}
			if client, now, ok := a.current(); ok {
				a.keepSignIn(client, now, choice)
			}
		}
		// Canceling a WeChat sign-in (starting another cancels the last one)
		// takes back the session it may have opened; that sign-in is not kept.
		if (path == "/api/auth/wechat/cancel" || path == "/api/auth/wechat/start") && signed && !a.windowSignedIn() {
			a.unkeep(nil, user)
		}
		return
	}
	a.server.ServeHTTP(w, r)
}

func (a *App) handleLocal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodPost && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "INVALID_REQUEST", "请求格式无效")
		return
	}
	switch {
	case r.URL.Path == "/api/local/settings" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, a.view())
	case r.URL.Path == "/api/local/settings" && r.Method == http.MethodPost:
		a.updateSettings(w, r)
	case r.URL.Path == "/api/local/model-test" && r.Method == http.MethodPost:
		a.testModel(w, r)
	case r.URL.Path == "/api/local/model-list" && r.Method == http.MethodPost:
		a.handleModelList(w, r)
	case r.URL.Path == "/api/local/spending/questions" && r.Method == http.MethodGet:
		a.handleQuestionSpending(w, r)
	case r.URL.Path == "/api/local/open" && r.Method == http.MethodPost:
		a.openExternal(w, r)
	case r.URL.Path == "/api/local/resume" && r.Method == http.MethodPost:
		a.handleResume(w, r)
	case r.URL.Path == "/api/local/accounts/use" && r.Method == http.MethodPost:
		a.handleUseAccount(w, r)
	case r.URL.Path == "/api/local/accounts/leave" && r.Method == http.MethodPost:
		a.handleLeave(w, r)
	case r.URL.Path == "/api/local/accounts/forget" && r.Method == http.MethodPost:
		a.handleForgetAccount(w, r)
	case r.URL.Path == "/api/local/accounts/update" && r.Method == http.MethodPost:
		a.handleUpdateAccount(w, r)
	case r.URL.Path == "/api/local/history" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, historyView{Current: buildinfo.Current(), Entries: release.History()})
	case r.URL.Path == "/api/local/update" && r.Method == http.MethodGet,
		(r.URL.Path == "/api/local/update/check" || r.URL.Path == "/api/local/update/download" || r.URL.Path == "/api/local/update/cancel" || r.URL.Path == "/api/local/update/apply") && r.Method == http.MethodPost:
		a.handleUpdate(w, r)
	case localPaths[r.URL.Path]:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不支持")
	default:
		writeError(w, http.StatusNotFound, "NOT_FOUND", "接口不存在")
	}
}

// localPaths are the paths handleLocal serves, so that another method on
// one of them is told so.
var localPaths = map[string]bool{
	"/api/local/settings": true, "/api/local/model-test": true, "/api/local/model-list": true, "/api/local/spending/questions": true,
	"/api/local/open": true, "/api/local/resume": true, "/api/local/history": true,
	"/api/local/update": true, "/api/local/update/check": true, "/api/local/update/download": true, "/api/local/update/cancel": true, "/api/local/update/apply": true,
	"/api/local/accounts/use": true, "/api/local/accounts/leave": true, "/api/local/accounts/forget": true, "/api/local/accounts/update": true,
}

type settingsView struct {
	Mode                 string    `json:"mode"`
	Version              string    `json:"version"`
	DataDir              string    `json:"data_dir"`
	SecretStore          string    `json:"secret_store"`
	Model                modelView `json:"model"`
	UploadAnswers        bool      `json:"upload_answers"`
	FirstRunAcknowledged bool      `json:"first_run_acknowledged"`
	// Accounts is the accounts that signed in on this computer, the last one
	// used first, and what is kept for each (accounts.go). It is empty
	// without a keychain, which then keeps nothing.
	Accounts []accountView `json:"accounts"`
	// Spending is the model's spending limits and this month's spending.
	Spending spendingView `json:"spending"`
	// AutoUpdate is whether the program looks for updates by itself, and
	// Update the updater's state; absent where the program does not update
	// itself.
	AutoUpdate bool          `json:"auto_update"`
	Update     *UpdateStatus `json:"update,omitempty"`
	// Background is the choices about the program's work with its window
	// closed; absent where it does not go on working then.
	Background *backgroundView `json:"background,omitempty"`
	// Cloud is the shared answer bank's state; absent when it is turned off.
	Cloud *cloudsync.State `json:"cloud,omitempty"`
}

type backgroundView struct {
	Notify      bool `json:"notify"`
	KeepAwake   bool `json:"keep_awake"`
	CloseToTray bool `json:"close_to_tray"`
	// NoticesOff is set when the computer keeps the notifications from
	// showing (Options.NoticesOff).
	NoticesOff bool `json:"notices_off,omitempty"`
}

// view is what the settings page shows. Only the settings are read under
// the lock; the accounts, the spending and the rest are read after it, so a
// slow read of the disk keeps no other request waiting.
func (a *App) view() settingsView {
	a.mu.Lock()
	key, s := a.modelKey, a.settings
	a.mu.Unlock()
	view := settingsView{
		Mode: "local", Version: buildinfo.Current(), DataDir: a.dir, SecretStore: a.secrets.Kind(),
		Model:         newModelView(key, s),
		UploadAnswers: !s.UploadAnswersOff, FirstRunAcknowledged: s.FirstRunAcknowledged,
		Accounts:   a.accountViews(),
		Spending:   a.spending(s),
		AutoUpdate: !s.AutoUpdateOff,
	}
	if a.cloud != nil {
		state := a.cloud.State()
		view.Cloud = &state
	}
	if a.updates != nil {
		status := a.updates.Status()
		view.Update = &status
	}
	if a.background {
		view.Background = &backgroundView{Notify: !s.NotifyOff, KeepAwake: !s.KeepAwakeOff, CloseToTray: !s.CloseToTrayOff,
			NoticesOff: a.noticesOff != nil && a.noticesOff()}
	}
	return view
}

// keyHint shows only enough of a key to recognise it.
func keyHint(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "…"
	}
	return key[:3] + "…" + key[len(key)-4:]
}

type settingsUpdate struct {
	APIKey               *string `json:"api_key"`
	ClearAPIKey          bool    `json:"clear_api_key"`
	ModelBaseURL         *string `json:"model_base_url"`
	UploadAnswers        *bool   `json:"upload_answers"`
	FirstRunAcknowledged *bool   `json:"first_run_acknowledged"`
	// The model and, for one not DeepSeek's, its price in fen per million
	// tokens (zero for the default).
	Model          *string `json:"model"`
	ModelInputFen  *int64  `json:"model_input_fen"`
	ModelOutputFen *int64  `json:"model_output_fen"`
	// The spending limits in fen; zero is no limit.
	QuestionSpendLimitFen *int64 `json:"question_spend_limit_fen"`
	MonthSpendLimitFen    *int64 `json:"month_spend_limit_fen"`
	AutoUpdate            *bool  `json:"auto_update"`
	Notify                *bool  `json:"notify"`
	KeepAwake             *bool  `json:"keep_awake"`
	CloseToTray           *bool  `json:"close_to_tray"`
}

func (a *App) updateSettings(w http.ResponseWriter, r *http.Request) {
	var input settingsUpdate
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "设置内容无效")
		return
	}
	if input.APIKey != nil && input.ClearAPIKey {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "不能同时填写和清除 API key")
		return
	}
	if status, refusal := a.changeSettings(input); refusal != nil {
		writeError(w, status, refusal.Code, refusal.Message)
		return
	}
	writeJSON(w, http.StatusOK, a.view())
}

// changeSettings applies a change of the settings, or says why it refuses it.
func (a *App) changeSettings(input settingsUpdate) (int, *apiError) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key, next := a.modelKey, a.settings
	if input.APIKey != nil {
		value := strings.TrimSpace(*input.APIKey)
		if !validAPIKey(value) {
			return http.StatusBadRequest, &apiError{Code: "INVALID_API_KEY", Message: apiKeyMessage}
		}
		key = value
	}
	if input.ClearAPIKey {
		key = ""
	}
	if input.ModelBaseURL != nil {
		value := normalizeBaseURL(*input.ModelBaseURL)
		if value != "" && !validBaseURL(value) {
			return http.StatusBadRequest, &apiError{Code: "INVALID_BASE_URL", Message: baseURLMessage}
		}
		next.ModelBaseURL = value
	}
	if input.Model != nil {
		value := strings.TrimSpace(*input.Model)
		if !validModelName(value) {
			return http.StatusBadRequest, &apiError{Code: "INVALID_MODEL", Message: "模型名不对：最多 200 个字符，不能有空格"}
		}
		next.Model = value
	}
	// A change of service or model must leave one the service can answer.
	// Settings that already lacked it (from an earlier version) can still
	// be changed in other ways; the page asks for the model.
	if (input.ModelBaseURL != nil || input.Model != nil) && !modelChosen(next) {
		return http.StatusBadRequest, &apiError{Code: "MODEL_REQUIRED", Message: modelNameMessage}
	}
	for _, price := range []struct {
		value *int64
		field *int64
	}{{input.ModelInputFen, &next.ModelInputFen}, {input.ModelOutputFen, &next.ModelOutputFen}} {
		if price.value == nil {
			continue
		}
		if !validModelPrice(*price.value) {
			return http.StatusBadRequest, &apiError{Code: "INVALID_MODEL_PRICE", Message: "模型价格无效：请填每百万 token 0 到 10000 元"}
		}
		*price.field = *price.value
	}
	if input.UploadAnswers != nil {
		next.UploadAnswersOff = !*input.UploadAnswers
	}
	if input.FirstRunAcknowledged != nil {
		next.FirstRunAcknowledged = next.FirstRunAcknowledged || *input.FirstRunAcknowledged
	}
	if input.AutoUpdate != nil {
		next.AutoUpdateOff = !*input.AutoUpdate
	}
	if a.background {
		for _, choice := range []struct {
			value *bool
			off   *bool
		}{{input.Notify, &next.NotifyOff}, {input.KeepAwake, &next.KeepAwakeOff}, {input.CloseToTray, &next.CloseToTrayOff}} {
			if choice.value != nil {
				*choice.off = !*choice.value
			}
		}
	}
	for _, limit := range []struct {
		value *int64
		field *int64
	}{{input.QuestionSpendLimitFen, &next.QuestionSpendLimitFen}, {input.MonthSpendLimitFen, &next.MonthSpendLimitFen}} {
		if limit.value == nil {
			continue
		}
		if !validSpendLimit(*limit.value) {
			return http.StatusBadRequest, &apiError{Code: "INVALID_SPEND_LIMIT", Message: "花费上限无效：请填 0 到 10000 元之间的金额，空着表示不限"}
		}
		*limit.field = *limit.value
	}
	modelChanged := key != a.modelKey || runtimeModel(key, next) != runtimeModel(a.modelKey, a.settings)
	// Switch the model first: if that fails nothing is saved. If saving then
	// fails, switch back, so the page never shows a key the service does not use.
	if modelChanged {
		if err := a.runtime.SetModel(runtimeModel(key, next)); err != nil {
			return http.StatusInternalServerError, &apiError{Code: "MODEL_SETUP_FAILED", Message: "模型设置未能生效"}
		}
	}
	revert := func() {
		if modelChanged {
			_ = a.runtime.SetModel(runtimeModel(a.modelKey, a.settings))
		}
	}
	if key != a.modelKey {
		var err error
		if key == "" {
			err = a.secrets.Delete(modelKeySecret)
		} else {
			err = a.secrets.Set(modelKeySecret, key)
		}
		if err != nil {
			revert()
			return http.StatusInternalServerError, &apiError{Code: "SECRET_STORE_FAILED", Message: "保存到系统钥匙串失败"}
		}
	}
	if next != a.settings {
		if err := saveSettings(a.dir, next); err != nil {
			revert()
			return http.StatusInternalServerError, &apiError{Code: "SETTINGS_SAVE_FAILED", Message: "保存设置失败"}
		}
	}
	a.modelKey, a.settings = key, next
	a.sharing.Store(!next.UploadAnswersOff)
	a.applySpendLimits(next)
	if a.updates != nil {
		a.updates.SetAuto(!next.AutoUpdateOff)
	}
	return http.StatusOK, nil
}

func validAPIKey(value string) bool {
	if len(value) < 8 || len(value) > 512 {
		return false
	}
	for _, r := range value {
		if r < '!' || r > '~' {
			return false
		}
	}
	return true
}

// validBaseURL accepts an https endpoint, or plain http on this computer for
// a locally run model.
func validBaseURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.IsLoopback()
	}
	return false
}

type modelTestResult struct {
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Balances []balanceAmount `json:"balances,omitempty"`
	// Listed says that the test asked for the service's models, the way a
	// model other than DeepSeek's is tested; Models counts them and Missing
	// says that the chosen model is not among them.
	Listed  bool `json:"listed,omitempty"`
	Models  int  `json:"models,omitempty"`
	Missing bool `json:"missing,omitempty"`
}

type balanceAmount struct {
	Currency string `json:"currency"`
	Total    string `json:"total"`
}

// testModel checks the saved key without generating anything: for
// DeepSeek's models by reading the account balance, for another model by
// listing the service's models, which should have it.
func (a *App) testModel(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	key, base, model, chosen := a.modelKey, a.settings.ModelBaseURL, a.settings.Model, modelChosen(a.settings)
	a.mu.Unlock()
	if key == "" {
		writeJSON(w, http.StatusOK, modelTestResult{Error: "not_configured"})
		return
	}
	if !chosen {
		writeJSON(w, http.StatusOK, modelTestResult{Error: "model_required"})
		return
	}
	if model != "" && !answer.DeepSeekModel(model) {
		models, err := answer.ListModels(r.Context(), answer.Config{APIKey: key, BaseURL: base, Timeout: 15 * time.Second})
		if err != nil {
			writeJSON(w, http.StatusOK, modelTestResult{Error: modelTestError(err), Listed: true})
			return
		}
		out := modelTestResult{OK: true, Listed: true, Models: len(models), Missing: len(models) > 0}
		for _, listed := range models {
			if listed == model {
				out.Missing = false
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	provider, err := answer.NewDeepSeek(answer.Config{APIKey: key, BaseURL: base, Timeout: 15 * time.Second})
	if err != nil {
		writeJSON(w, http.StatusOK, modelTestResult{Error: "unsupported"})
		return
	}
	balance, err := provider.ReadBalance(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, modelTestResult{Error: modelTestError(err)})
		return
	}
	out := modelTestResult{OK: balance.IsAvailable}
	if !balance.IsAvailable {
		out.Error = "payment_required"
	}
	for _, info := range balance.BalanceInfos {
		out.Balances = append(out.Balances, balanceAmount{Currency: info.Currency, Total: info.TotalBalance})
	}
	writeJSON(w, http.StatusOK, out)
}

func modelTestError(err error) string {
	var providerErr *answer.Error
	if errors.As(err, &providerErr) {
		switch {
		case providerErr.HTTPStatus == http.StatusUnauthorized || providerErr.HTTPStatus == http.StatusForbidden:
			return "unauthorized"
		case providerErr.HTTPStatus == http.StatusPaymentRequired:
			return "payment_required"
		case providerErr.HTTPStatus == http.StatusNotFound || providerErr.Kind == "invalid_provider_response":
			return "unsupported"
		}
	}
	return "network"
}

type envelope struct {
	Data      any       `json:"data"`
	Error     *apiError `json:"error"`
	RequestID string    `json:"requestId"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// handleResume signs the window in with the last account used, if it signs
// in by itself and Educoder still accepts what is kept for it, and says how
// that went (see the resume constants). The page asks once as it opens.
func (a *App) handleResume(w http.ResponseWriter, r *http.Request) {
	var input struct{}
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": a.resume(r.Context())})
}

// openExternal shows an https page, such as a level on Educoder, in the
// system browser.
func (a *App) openExternal(w http.ResponseWriter, r *http.Request) {
	var input struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	target, ok := externalURL(input.URL)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_URL", "只能打开 https 网页")
		return
	}
	if a.openURL == nil {
		writeError(w, http.StatusNotImplemented, "OPEN_UNAVAILABLE", "请在浏览器里打开这个链接")
		return
	}
	if err := a.openURL(target); err != nil {
		writeError(w, http.StatusInternalServerError, "OPEN_FAILED", "打不开浏览器，请手动打开这个链接")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"opened": true})
}

// externalURL accepts an https address of a named site and returns it
// re-encoded. Anything else (other schemes, credentials, IP addresses, odd
// ports) could reach a local program or service through the system's URL
// handler, so it is refused.
func externalURL(raw string) (string, bool) {
	if len(raw) > 2048 {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Opaque != "" || parsed.Port() != "" {
		return "", false
	}
	host := parsed.Hostname()
	if host == "" || !strings.Contains(host, ".") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return "", false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "", false
	}
	for _, r := range host {
		if !(r == '-' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "", false
		}
	}
	return parsed.String(), true
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope{Data: data})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope{Error: &apiError{Code: code, Message: message}})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("expected one JSON object")
	}
	return nil
}
