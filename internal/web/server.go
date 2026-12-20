package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/internal/avatar"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/taskservice"
)

// SessionCookieName names the cookie that carries a signed-in session.
const SessionCookieName = "educoder_web_session"

type Config struct {
	HTTPAddr           string
	WebOrigin          string
	APIBaseURL         string
	SessionTTL         time.Duration
	StaticDir          string
	CookieSecure       bool
	DataDir            string
	JobWorkers         int
	JobQueueSize       int
	JobPerOwner        int
	JobPerOwnerRunning int
	JobTimeout         time.Duration
	ModelConcurrency   int
	ModelTimeout       time.Duration
	// Upstream request limits per Educoder account and for the whole process.
	UpstreamAccountConcurrency int
	UpstreamGlobalConcurrency  int
	// HomeworkParallelism bounds concurrent homeworks inside one course job.
	HomeworkParallelism int
	// CollectionWorkers sizes the separate read-only collection lane.
	CollectionWorkers int
	// ProFreshSolve lets a level's last model call solve afresh from the
	// problem with the Pro model after two unsuccessful attempts.
	ProFreshSolve        bool
	ModelAPIKeyFile      string
	ModelBaseURL         string
	PlatformAdminUserIDs []int64
	// TrustedProxies are the peers allowed to state the client address they
	// forward, used only for the per-source login budgets.
	TrustedProxies []netip.Prefix
	// StaticFS, when set, replaces StaticDir: the packaged desktop client
	// carries its interface inside the executable.
	StaticFS fs.FS
	// Shared is the desktop client's shared answer bank: runs ask it before
	// the model and report formal results to it. The hosted service leaves
	// it nil; its own question bank is the shared bank.
	Shared taskservice.Shared
	// JobGate, when set, may refuse new answer jobs with a message for the
	// student, for example when the shared bank says this client is too old
	// to work on Educoder safely.
	JobGate func() error
	// OnLogin, when set, learns each account that signs in.
	OnLogin func(client EducoderClient, user educoder.User)
	// ResumeStoppedJobs starts again, at each sign-in, the account's
	// whole-assignment jobs that quitting or a crash stopped (see
	// resumeStoppedJobs). The desktop client sets it.
	ResumeStoppedJobs bool
	// SpendLimits keeps model spending within the limits the desktop client's
	// student sets (JobRuntime.SetSpendLimits): every job carries the wallet,
	// and the task service's own budgets step aside.
	SpendLimits bool
	// JobFinished, when set, learns each answer job that ended in a way the
	// student should hear about (NoticeFor), on a goroutine of its own. The
	// desktop client shows it as a system notification.
	JobFinished          func(JobNotice)
	PaymentBaseURL       string
	PaymentPID           string
	PaymentKeyFile       string
	PaymentNotifyURL     string
	PaymentReturnURL     string
	PaymentMultiplierBPS int64
	PaymentMinimumFen    int64
	PaymentCapFen        int64
}

func DefaultConfig() Config {
	return Config{HTTPAddr: "0.0.0.0:11454", APIBaseURL: educoder.DefaultBaseURL, SessionTTL: 8 * time.Hour, StaticDir: filepath.FromSlash("web"), DataDir: "data", JobWorkers: 16, JobQueueSize: 256, JobPerOwner: 16, JobPerOwnerRunning: 4, JobTimeout: 2 * time.Hour, ModelConcurrency: 16, ModelTimeout: 4 * time.Minute, UpstreamAccountConcurrency: educoder.DefaultAccountUpstreamConcurrency, UpstreamGlobalConcurrency: educoder.DefaultGlobalUpstreamConcurrency, HomeworkParallelism: 3, CollectionWorkers: 2, ProFreshSolve: true, TrustedProxies: defaultTrustedProxies()}
}

func LoadConfig() (Config, error) {
	cfg := DefaultConfig()
	if value := strings.TrimSpace(os.Getenv("HTTP_ADDR")); value != "" {
		cfg.HTTPAddr = value
	}
	if value := strings.TrimSpace(os.Getenv("WEB_ORIGIN")); value != "" {
		cfg.WebOrigin = strings.TrimRight(value, "/")
	}
	if value := strings.TrimSpace(os.Getenv("EDUCODER_API_BASE_URL")); value != "" {
		cfg.APIBaseURL = strings.TrimRight(value, "/")
	}
	if value := strings.TrimSpace(os.Getenv("SESSION_TTL")); value != "" {
		ttl, err := time.ParseDuration(value)
		if err != nil || ttl <= 0 {
			return Config{}, fmt.Errorf("invalid SESSION_TTL")
		}
		cfg.SessionTTL = ttl
	}
	if value := strings.TrimSpace(os.Getenv("WEB_STATIC_DIR")); value != "" {
		cfg.StaticDir = value
	}
	if value := strings.TrimSpace(os.Getenv("WEB_COOKIE_SECURE")); value != "" {
		secure, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("invalid WEB_COOKIE_SECURE")
		}
		cfg.CookieSecure = secure
	}
	if cfg.WebOrigin != "" && !validOrigin(cfg.WebOrigin) {
		return Config{}, errors.New("invalid WEB_ORIGIN: expected an exact http(s) origin")
	}
	if err := loadJobConfig(&cfg); err != nil {
		return Config{}, err
	}
	if err := loadPlatformConfig(&cfg); err != nil {
		return Config{}, err
	}
	loadPaymentConfig(&cfg)
	return cfg, nil
}

func loadPaymentConfig(cfg *Config) {
	cfg.PaymentBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("PAYMENT_BASE_URL")), "/")
	cfg.PaymentPID = strings.TrimSpace(os.Getenv("PAYMENT_PID"))
	cfg.PaymentKeyFile = strings.TrimSpace(os.Getenv("PAYMENT_KEY_FILE"))
	cfg.PaymentNotifyURL = strings.TrimSpace(os.Getenv("PAYMENT_NOTIFY_URL"))
	cfg.PaymentReturnURL = strings.TrimSpace(os.Getenv("PAYMENT_RETURN_URL"))
	cfg.PaymentMultiplierBPS = 20000
	cfg.PaymentMinimumFen = 10
	cfg.PaymentCapFen = 300
}

type ClientFactory func(baseURL string) EducoderClient

type Server struct {
	config              Config
	store               *SessionStore
	factory             ClientFactory
	static              http.Handler
	avatars             *avatar.Service
	jobs                *JobRuntime
	platform            *platformStore
	loginLimits         *loginLimiter
	wechatLogins        *wechatLoginStore
	questionBankSummary questionBankSummaryCache
	hostedCaches
	settledProgress *settledProgressCache
	autoRetry       autoRetryScheduler
	billing         Billing
	payment         PaymentGateway
}

// Billing is implemented by the hosted platform store.
type BillingOrder struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	OutTradeNo string     `json:"out_trade_no"`
	TradeNo    string     `json:"trade_no,omitempty"`
	Method     string     `json:"method"`
	AmountFen  int64      `json:"amount_fen"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	PaidAt     *time.Time `json:"paid_at,omitempty"`
}

type BillingEntry struct {
	ID              int64     `json:"id"`
	UserID          string    `json:"user_id"`
	Kind            string    `json:"kind"`
	AmountFen       int64     `json:"amount_fen"`
	BalanceAfterFen int64     `json:"balance_after_fen"`
	RefType         string    `json:"ref_type"`
	RefID           string    `json:"ref_id"`
	Note            string    `json:"note,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type PaymentCreateRequest struct {
	Type, OutTradeNo, NotifyURL, ReturnURL, Name, Param, ClientIP, Device string
	MoneyFen                                                              int64
}
type PaymentCreateResult struct {
	TradeNo string `json:"trade_no"`
	PayURL  string `json:"payurl,omitempty"`
	QRCode  string `json:"qrcode,omitempty"`
	Scheme  string `json:"urlscheme,omitempty"`
}
type PaymentNotification struct {
	PID        string `json:"pid"`
	TradeNo    string `json:"trade_no"`
	OutTradeNo string `json:"out_trade_no"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	Status     string `json:"trade_status"`
	Param      string `json:"param,omitempty"`
	MoneyFen   int64  `json:"money_fen"`
}
type PaymentOrderStatus struct {
	TradeNo    string `json:"trade_no"`
	OutTradeNo string `json:"out_trade_no"`
	Type       string `json:"type"`
	Param      string `json:"param,omitempty"`
	MoneyFen   int64  `json:"money_fen"`
	Paid       bool   `json:"paid"`
}

type Billing interface {
	Balance(context.Context, string) (int64, error)
	CanStart(context.Context, string) (bool, int64, error)
	CreateTopUp(context.Context, string, string, int64, string) (BillingOrder, error)
	FailTopUp(context.Context, string) error
	CreditTopUp(context.Context, string, int64, string) error
	ChargeLevel(context.Context, string, string, string, int64, string) (bool, error)
	Ledger(context.Context, string, int) ([]BillingEntry, error)
}

type PaymentGateway interface {
	CreateOrder(context.Context, PaymentCreateRequest) (PaymentCreateResult, error)
	VerifyNotification(url.Values) (PaymentNotification, error)
	QueryOrder(context.Context, string, string) (PaymentOrderStatus, error)
}

func (s *Server) AttachBilling(b Billing)        { s.billing = b }
func (s *Server) AttachPayment(p PaymentGateway) { s.payment = p }

func NewServer(config Config) *Server {
	return NewServerWithFactory(config, func(baseURL string) EducoderClient { return educoder.New(baseURL) })
}

func NewServerWithFactory(config Config, factory ClientFactory) *Server {
	if config.HTTPAddr == "" {
		config.HTTPAddr = "0.0.0.0:11454"
	}
	if strings.HasPrefix(strings.ToLower(config.WebOrigin), "https://") {
		config.CookieSecure = true
	}
	if config.APIBaseURL == "" {
		config.APIBaseURL = educoder.DefaultBaseURL
	}
	if config.SessionTTL <= 0 {
		config.SessionTTL = 8 * time.Hour
	}
	if config.StaticDir == "" {
		config.StaticDir = filepath.FromSlash("web")
	}
	if config.TrustedProxies == nil {
		config.TrustedProxies = defaultTrustedProxies()
	}
	if factory == nil {
		factory = func(baseURL string) EducoderClient { return educoder.New(baseURL) }
	}
	s := &Server{config: config, store: NewSessionStore(config.SessionTTL), factory: factory, avatars: avatar.New(), loginLimits: newLoginLimiter(), wechatLogins: newWeChatLoginStore(), settledProgress: newSettledProgressCache()}
	if config.StaticFS != nil {
		s.static = newStaticHandlerFS(config.StaticFS)
	} else {
		s.static = newStaticHandler(config.StaticDir)
	}
	return s
}

func (s *Server) Store() *SessionStore { return s.store }

func (s *Server) Handler() http.Handler { return s }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := newRequestID()
	w.Header().Set("X-Request-Id", requestID)
	w.Header().Set("X-App-Version", buildinfo.Current())
	if assets, ok := s.static.(interface{ assetRevision() string }); ok {
		w.Header().Set("X-App-Asset-Revision", assets.assetRevision())
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
	if r.URL.Path == "/healthz" || r.URL.Path == "/version" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			s.writeError(w, requestID, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不支持")
			return
		}
		var result any = buildinfo.Release()
		if r.URL.Path == "/healthz" {
			result = struct {
				Status string `json:"status"`
				buildinfo.Info
			}{Status: "ok", Info: buildinfo.Release()}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(result)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if !s.cors(w, r, requestID) {
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.handleAPI(w, r, requestID)
		return
	}
	if s.servePage(w, r) {
		return
	}
	s.static.ServeHTTP(w, r)
}

// The deployed browser and API share one origin. WEB_ORIGIN is an optional exact
// development origin; a wildcard never grants credentialed access. Matching
// the request Host also works behind the user's TLS-terminating reverse proxy.
func (s *Server) cors(w http.ResponseWriter, r *http.Request, requestID string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			s.writeError(w, requestID, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "请求来源不匹配")
			return false
		}
		return true
	}
	parsed, err := url.Parse(origin)
	allowed := err == nil && validOrigin(origin)
	if s.config.WebOrigin != "" {
		allowed = allowed && origin == s.config.WebOrigin
	} else {
		allowed = allowed && strings.EqualFold(parsed.Host, r.Host)
	}
	if !allowed {
		s.writeError(w, requestID, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "请求来源不匹配")
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-Id, Idempotency-Key")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Add("Vary", "Origin")
	return true
}

func validOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" && parsed.User == nil && parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == ""
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request, requestID string) {
	if s.handleHostedAPI(w, r, requestID) {
		return
	}
	if r.URL.Path == "/api/question-bank/summary" {
		s.handleQuestionBankSummary(w, r, requestID)
		return
	}
	if r.URL.Path == "/api/jobs" || strings.HasPrefix(r.URL.Path, "/api/jobs/") {
		s.handleJobs(w, r, requestID)
		return
	}
	if r.URL.Path == "/api/avatar" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			s.methodError(w, requestID)
			return
		}
		session, ok := s.requireSession(w, r, requestID)
		if !ok {
			return
		}
		if r.URL.RawQuery != "" {
			s.writeError(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "头像接口不接受自定义地址")
			return
		}
		s.avatars.Serve(w, r, session.AvatarKey)
		return
	}
	parts := splitPath(r.URL.Path)
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "auth" && parts[2] == "wechat" {
		s.handleWeChatLogin(w, r, requestID, parts[3])
		return
	}
	if len(parts) == 2 && parts[0] == "api" && parts[1] == "collections" {
		s.handleCollection(w, r, requestID)
		return
	}
	if len(parts) == 3 && parts[0] == "api" && parts[1] == "auth" && parts[2] == "login" {
		if r.Method != http.MethodPost {
			s.methodError(w, requestID)
			return
		}
		s.handleLogin(w, r, requestID)
		return
	}
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "auth" && parts[2] == "sms" {
		if r.Method != http.MethodPost {
			s.methodError(w, requestID)
			return
		}
		switch parts[3] {
		case "send":
			s.handleSendPhoneCode(w, r, requestID)
		case "login":
			s.handlePhoneLogin(w, r, requestID)
		default:
			s.writeError(w, requestID, http.StatusNotFound, "NOT_FOUND", "接口不存在")
		}
		return
	}
	if len(parts) == 3 && parts[0] == "api" && parts[1] == "auth" && parts[2] == "me" {
		if r.Method != http.MethodGet {
			s.methodError(w, requestID)
			return
		}
		s.handleMe(w, r, requestID)
		return
	}
	if len(parts) == 3 && parts[0] == "api" && parts[1] == "auth" && parts[2] == "logout" {
		if r.Method != http.MethodPost {
			s.methodError(w, requestID)
			return
		}
		s.handleLogout(w, r, requestID)
		return
	}
	if len(parts) == 2 && parts[0] == "api" && parts[1] == "courses" {
		if r.Method != http.MethodGet {
			s.methodError(w, requestID)
			return
		}
		s.handleCourses(w, r, requestID)
		return
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "courses" {
		if r.Method != http.MethodGet {
			s.methodError(w, requestID)
			return
		}
		course := parts[2]
		if len(parts) == 4 && parts[3] == "homeworks" {
			s.handleHomeworks(w, r, requestID, course)
			return
		}
		if len(parts) == 4 && parts[3] == "exercises" {
			s.handleExercises(w, r, requestID, course)
			return
		}
		if len(parts) == 6 && (parts[3] == "homeworks" || parts[3] == "tasks") && parts[5] == "enter" {
			s.handleEnter(w, r, requestID, course, parts[4])
			return
		}
	}
	s.writeError(w, requestID, http.StatusNotFound, "NOT_FOUND", "接口不存在")
}

func splitPath(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request, requestID string) {
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !s.loginLimits.allow("source:"+s.loginSource(r), loginSourceBudget) {
		s.loginRateError(w, requestID)
		return
	}
	if err := decodeJSON(r, &input); err != nil || strings.TrimSpace(input.Login) == "" || input.Password == "" || len(input.Login) > 256 || len(input.Password) > 4096 {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "请输入账号和密码")
		return
	}
	if !s.loginLimits.allow(loginAccountKey(input.Login), 12) {
		s.loginRateError(w, requestID)
		return
	}
	client := s.factory(s.config.APIBaseURL)
	ctx := r.Context()
	user, err := client.Login(ctx, strings.TrimSpace(input.Login), input.Password)
	input.Password = ""
	if err != nil || user == nil || user.Login == "" || (s.platform != nil && user.UserID <= 0) {
		s.writeError(w, requestID, http.StatusUnauthorized, "AUTH_FAILED", "登录失败，请检查账号或密码")
		return
	}
	// Password and phone-code authentication share the same platform identity
	// and server-side session lifecycle.
	s.completeLogin(w, r, requestID, client, user)
}

// Profile requests stay on the authenticated protocol client. Only a public
// User resource key is retained; the browser never receives the upstream URL,
// image query string, cookies or arbitrary external fetch capability.
func resolveAvatarKey(ctx context.Context, client EducoderClient, user educoder.User) string {
	if recorder, ok := client.(interface {
		RecordedRequest(context.Context, string, string, url.Values, json.RawMessage) (*educoder.RecordedResponse, error)
	}); ok {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		response, err := recorder.RecordedRequest(ctx, http.MethodGet, "/api/users/get_user_info.json", url.Values{"school": {"1"}}, nil)
		if err == nil && response != nil && response.StatusCode == http.StatusOK {
			var profile map[string]json.RawMessage
			if json.Unmarshal(response.Body, &profile) == nil {
				for _, field := range []string{"image_url", "avatar_url", "avatar", "image"} {
					var value string
					if json.Unmarshal(profile[field], &value) == nil {
						if key, ok := avatar.Key(value); ok {
							return key
						}
					}
				}
			}
		}
	}
	if user.UserID > 0 {
		return strconv.FormatInt(user.UserID, 10)
	}
	return "b"
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, requestID string) {
	session, ok := s.requireSession(w, r, requestID)
	if !ok {
		return
	}
	s.writeJSON(w, requestID, http.StatusOK, map[string]any{"user": toUserDTO(session.User), "platform": principalDTO(session.Principal)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, requestID string) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		s.store.Delete(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.config.CookieSecure})
	s.writeJSON(w, requestID, http.StatusOK, map[string]any{"loggedOut": true})
}

func (s *Server) handleCourses(w http.ResponseWriter, r *http.Request, requestID string) {
	session, ok := s.requireSession(w, r, requestID)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "processing"
	}
	courses, err := session.Client.Courses(r.Context(), status)
	if err != nil {
		s.upstreamError(w, requestID)
		return
	}
	courses = enrichCourseMetadata(r.Context(), session.Client, courses)
	result := make([]courseDTO, 0, len(courses))
	s.rememberCourseLabels(r.Context(), courses)
	for _, course := range courses {
		result = append(result, toCourseDTO(course))
	}
	s.writeJSON(w, requestID, http.StatusOK, result)
}

func (s *Server) handleHomeworks(w http.ResponseWriter, r *http.Request, requestID, course string) {
	session, ok := s.requireSession(w, r, requestID)
	if !ok {
		return
	}
	if err := educoderIdentifier(course); err != nil {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_COURSE", "课堂标识无效")
		return
	}
	var homeworks []educoder.Homework
	var err error
	if catalog, ok := session.Client.(homeworkCatalogReader); ok {
		homeworks, err = catalog.HomeworksForDisplay(r.Context(), course, r.URL.Query().Get("category"))
	} else {
		homeworks, err = session.Client.Homeworks(r.Context(), course, r.URL.Query().Get("category"))
	}
	if err != nil {
		s.upstreamError(w, requestID)
		return
	}
	s.rememberHomeworkLabels(r.Context(), course, homeworks)
	homeworks = educoder.OpenHomeworks(homeworks, time.Now())
	result := serviceHomeworksSettled(r.Context(), session.Client, course, homeworks, s.settledProgress, sessionJobOwner(session))
	s.writeJSON(w, requestID, http.StatusOK, result)
}

func (s *Server) handleEnter(w http.ResponseWriter, r *http.Request, requestID, course, rawID string) {
	session, ok := s.requireSession(w, r, requestID)
	if !ok {
		return
	}
	if err := educoderIdentifier(course); err != nil {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_COURSE", "课堂标识无效")
		return
	}
	homeworkID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || homeworkID <= 0 {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_HOMEWORK", "作业标识无效")
		return
	}
	task, err := session.Client.Enter(r.Context(), course, homeworkID, r.URL.Query().Get("shixun"))
	if errors.Is(err, educoder.ErrHomeworkClosed) {
		s.writeError(w, requestID, http.StatusGone, "HOMEWORK_CLOSED", "这份作业已截止，无法安排服务")
		return
	}
	if err != nil || task == nil {
		s.upstreamError(w, requestID)
		return
	}
	if s.jobs != nil && s.jobs.bank != nil {
		_ = s.jobs.bank.RememberCollectionTarget(r.Context(), sessionJobOwner(session), collectionTarget(task))
	}
	s.writeJSON(w, requestID, http.StatusOK, toTaskDTO(*task))
}

type sessionState int

const (
	sessionValid sessionState = iota
	sessionMissing
	// sessionUnavailable means the platform store could not answer (busy,
	// closed or the request was canceled). It says nothing about the account,
	// so the session is kept.
	sessionUnavailable
)

// requireSession resolves the request's session and writes the failure
// response itself: 401 when the session is missing, revoked or belongs to a
// disabled account, 503 when the platform store could not be read. A transient
// store error must never log a user out, because signing back in needs the
// Educoder password again.
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request, requestID string) (Session, bool) {
	session, state := s.lookupSession(r)
	switch state {
	case sessionValid:
		return session, true
	case sessionUnavailable:
		s.writeError(w, requestID, http.StatusServiceUnavailable, "SESSION_CHECK_UNAVAILABLE", "服务繁忙，请稍后重试")
	default:
		s.authError(w, requestID)
	}
	return Session{}, false
}

func (s *Server) lookupSession(r *http.Request) (Session, sessionState) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return Session{}, sessionMissing
	}
	session, ok := s.store.Get(cookie.Value)
	if !ok {
		return Session{}, sessionMissing
	}
	return s.platformSession(r.Context(), cookie.Value, session)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, s.sessionCookie(id))
}

func (s *Server) sessionCookie(id string) *http.Cookie {
	maxAge := int(s.config.SessionTTL / time.Second)
	if maxAge < 1 {
		maxAge = 1
	}
	return &http.Cookie{Name: SessionCookieName, Value: id, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: s.config.CookieSecure, SameSite: http.SameSiteLaxMode}
}

func (s *Server) authError(w http.ResponseWriter, requestID string) {
	s.writeError(w, requestID, http.StatusUnauthorized, "AUTH_REQUIRED", "请先登录")
}

func (s *Server) upstreamError(w http.ResponseWriter, requestID string) {
	s.writeError(w, requestID, http.StatusBadGateway, "UPSTREAM_ERROR", "头歌服务暂时不可用，请稍后重试")
}

func (s *Server) methodError(w http.ResponseWriter, requestID string) {
	s.writeError(w, requestID, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不支持")
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type apiResponse struct {
	Data      any       `json:"data"`
	Error     *apiError `json:"error"`
	RequestID string    `json:"requestId"`
}

func (s *Server) writeJSON(w http.ResponseWriter, requestID string, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Data: data, Error: nil, RequestID: requestID})
}

func (s *Server) writeError(w http.ResponseWriter, requestID string, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Data: nil, Error: &apiError{Code: code, Message: message}, RequestID: requestID})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, (1<<20)+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.InputOffset() > 1<<20 {
		return errors.New("JSON body too large")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}

func educoderIdentifier(value string) error {
	if value == "" {
		return errors.New("empty identifier")
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return errors.New("invalid identifier")
		}
	}
	return nil
}

func newRequestID() string {
	// A request id is only a tracing aid; keep it opaque and independent from
	// upstream credentials or cookies.
	b := make([]byte, 16)
	if _, err := rand.Read(b); err == nil {
		return hex.EncodeToString(b)
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
