package web

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"educoder-cli/internal/clientaddr"
	"educoder-cli/internal/educoder"
)

func loadPlatformConfig(cfg *Config) error {
	if value := strings.TrimSpace(os.Getenv("PLATFORM_ADMIN_USER_IDS")); value != "" {
		for _, raw := range strings.Split(value, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if err != nil || id <= 0 {
				return errors.New("invalid PLATFORM_ADMIN_USER_IDS: use verified upstream numeric IDs")
			}
			cfg.PlatformAdminUserIDs = append(cfg.PlatformAdminUserIDs, id)
		}
	}
	if value, ok := os.LookupEnv("TRUSTED_PROXY_CIDRS"); ok && strings.TrimSpace(value) != "" {
		// An empty value keeps the defaults so an unset deployment variable
		// cannot silently collapse every student into one limiter bucket.
		proxies, err := clientaddr.Configure(value)
		if err != nil {
			return err
		}
		cfg.TrustedProxies = proxies
	}
	return nil
}

// The service publishes one port to a reverse proxy that terminates TLS on the
// same host, so the connecting address of a real user is the proxy, never the
// student. clientaddr.DefaultTrusted lists the peers that may state the client
// address they forward; TRUSTED_PROXY_CIDRS overrides it and "none" disables it.
var defaultTrustedProxyCIDRs = clientaddr.DefaultTrusted

// Per-address budgets are sized for a campus NAT: one classroom or one
// carrier gateway can put a hundred students behind a single address. Brute
// force is stopped per account and per phone number, SMS breadth by the
// service-wide budget; the per-address budget only slows one noisy client.
const (
	loginSourceBudget  = 600
	smsSourceBudget    = 200
	wechatSourceBudget = 300
)

func defaultTrustedProxies() []netip.Prefix { return clientaddr.DefaultPrefixes() }

func sessionJobOwner(session Session) string {
	if session.Principal.ID != "" {
		return session.Principal.Owner()
	}
	return accountJobOwner(session.User.Login)
}

func principalDTO(user Principal) map[string]any {
	if user.ID == "" {
		return map[string]any{"role": "user", "status": "active"}
	}
	return map[string]any{"id": user.ID, "tenant_id": user.TenantID, "role": user.Role, "status": user.Status}
}

// loginLimit is one key's window: when it began and how much of its budget
// the key has used since.
type loginLimit struct {
	key   string
	start time.Time
	count int
}

// loginLimiter counts sign-in attempts per key (a network, an account, a
// phone) in fixed five-minute windows. It holds at most loginLimiterKeys
// windows, ordered by when they began: a full table forgets the oldest to
// make room, so a caller cycling through fresh addresses can only shorten the
// memory of old windows, never lock everyone else out, which a table that
// refused new keys when full let a handful of addresses do for the whole site.
type loginLimiter struct {
	mu    sync.Mutex
	items map[string]*list.Element // of *loginLimit
	order *list.List               // windows, oldest first
	now   func() time.Time
}

const (
	loginLimitWindow = 5 * time.Minute
	loginLimiterKeys = 10000
)

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{items: make(map[string]*list.Element), order: list.New(), now: time.Now}
}

// allow counts one attempt for key and reports whether it is within max for
// the current window.
func (l *loginLimiter) allow(key string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	value := l.window(key, l.now())
	if value.count >= max {
		return false
	}
	value.count++
	return true
}

// allowAfter reports whether interval has passed since key was last allowed,
// and starts a new interval if so. interval is at most loginLimitWindow.
func (l *loginLimiter) allowAfter(key string, interval time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	value := l.window(key, now)
	if value.count > 0 && now.Sub(value.start) < interval {
		return false
	}
	value.start, value.count = now, 1
	l.order.MoveToBack(l.items[key])
	return true
}

// window returns key's current window, after dropping the windows that have
// ended; a key without one gets a new, empty window, the oldest giving way
// when the table is full.
func (l *loginLimiter) window(key string, now time.Time) *loginLimit {
	for front := l.order.Front(); front != nil; front = l.order.Front() {
		value := front.Value.(*loginLimit)
		if now.Sub(value.start) < loginLimitWindow {
			break
		}
		delete(l.items, value.key)
		l.order.Remove(front)
	}
	if element, ok := l.items[key]; ok {
		return element.Value.(*loginLimit)
	}
	if l.order.Len() >= loginLimiterKeys {
		oldest := l.order.Front()
		delete(l.items, oldest.Value.(*loginLimit).key)
		l.order.Remove(oldest)
	}
	value := &loginLimit{key: key, start: now}
	l.items[key] = l.order.PushBack(value)
	return value
}

func loginAccountKey(value string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(value))))
	return "account:" + hex.EncodeToString(sum[:])
}

func (s *Server) trustedProxy(value string) bool {
	return clientaddr.Trusted(s.config.TrustedProxies, value)
}

// loginSource identifies one client for the per-source login budgets. Behind
// the deployment's reverse proxy every student connects from the same address,
// which would make one shared bucket both useless against a single abuser and
// an outage for everyone else, so a forwarded address is believed when - and
// only when - the peer is a trusted proxy. A direct caller's headers are
// ignored, so nobody can choose their own bucket.
//
// It is the network a sign-in comes from: the client's IPv4 address,
// or the /64 its IPv6 address is in. One home or phone connection gets a
// whole /64, so counting single IPv6 addresses would give one computer an
// endless supply of fresh budgets.
func (s *Server) loginSource(r *http.Request) string {
	return sourceNetwork(clientaddr.Resolve(r, s.config.TrustedProxies))
}

func sourceNetwork(address string) string {
	addr, err := netip.ParseAddr(address)
	if err != nil || addr.Is4() {
		return address
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return address
	}
	return prefix.String()
}

func (s *Server) loginRateError(w http.ResponseWriter, requestID string) {
	w.Header().Set("Retry-After", "300")
	s.writeError(w, requestID, http.StatusTooManyRequests, "LOGIN_RATE_LIMITED", "登录尝试较多，请稍后重试")
}

type phoneAuthClient interface {
	SendPhoneVerificationCode(context.Context, string) error
	LoginWithPhone(context.Context, string, string) (*educoder.User, error)
}

func (s *Server) handleSendPhoneCode(w http.ResponseWriter, r *http.Request, requestID string) {
	if !s.loginLimits.allow("sms-source:"+s.loginSource(r), smsSourceBudget) {
		s.loginRateError(w, requestID)
		return
	}
	var input struct {
		Phone string `json:"phone"`
	}
	if err := decodeJSON(r, &input); err != nil || !validLoginPhone(input.Phone) {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "请输入 11 位手机号")
		return
	}
	input.Phone = strings.TrimSpace(input.Phone)
	phoneKey := "sms-phone:" + loginAccountKey(input.Phone)
	// Reserve before sending. A lost upstream reply may still have sent SMS;
	// neither another tab nor an immediate retry may trigger another message.
	if !s.loginLimits.allowAfter("sms-cooldown:"+phoneKey, time.Minute) {
		w.Header().Set("Retry-After", "60")
		s.writeError(w, requestID, http.StatusTooManyRequests, "LOGIN_RATE_LIMITED", "获取验证码较频繁，请稍后重试")
		return
	}
	if !s.loginLimits.allow(phoneKey, 3) {
		s.loginRateError(w, requestID)
		return
	}
	// Per-phone limits protect one victim; this bounds how many different
	// numbers the whole service can text in a window, so a caller that rotates
	// numbers cannot turn the login page into an SMS cannon. It is consumed
	// only once a request is about to reach the upstream sender.
	if !s.loginLimits.allow("sms-global", 300) {
		s.loginRateError(w, requestID)
		return
	}
	client, ok := s.factory(s.config.APIBaseURL).(phoneAuthClient)
	if !ok {
		s.writeError(w, requestID, http.StatusServiceUnavailable, "SMS_LOGIN_UNAVAILABLE", "手机验证码登录暂不可用")
		return
	}
	if err := client.SendPhoneVerificationCode(r.Context(), input.Phone); err != nil {
		if errors.Is(err, educoder.ErrPhoneNotRegistered) {
			s.writeError(w, requestID, http.StatusBadRequest, "PHONE_NOT_REGISTERED", "该手机号尚未关联头歌账号")
			return
		}
		s.writeError(w, requestID, http.StatusBadGateway, "SMS_SEND_FAILED", "验证码发送结果未确认，请先查看短信，稍后再试")
		return
	}
	s.writeJSON(w, requestID, http.StatusOK, map[string]any{"sent": true, "retryAfterSeconds": 60})
}

func (s *Server) handlePhoneLogin(w http.ResponseWriter, r *http.Request, requestID string) {
	if !s.loginLimits.allow("source:"+s.loginSource(r), loginSourceBudget) {
		s.loginRateError(w, requestID)
		return
	}
	var input struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := decodeJSON(r, &input); err != nil || !validLoginPhone(input.Phone) || strings.TrimSpace(input.Code) == "" || len(input.Code) > 128 {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "请输入手机号和短信验证码")
		return
	}
	input.Phone = strings.TrimSpace(input.Phone)
	if !s.loginLimits.allow(loginAccountKey(input.Phone), 12) {
		s.loginRateError(w, requestID)
		return
	}
	client := s.factory(s.config.APIBaseURL)
	phoneClient, ok := client.(phoneAuthClient)
	if !ok {
		s.writeError(w, requestID, http.StatusServiceUnavailable, "SMS_LOGIN_UNAVAILABLE", "手机验证码登录暂不可用")
		return
	}
	user, err := phoneClient.LoginWithPhone(r.Context(), input.Phone, input.Code)
	input.Code = ""
	if errors.Is(err, educoder.ErrLoginBindingRequired) {
		s.writeError(w, requestID, http.StatusConflict, "SMS_BINDING_REQUIRED", "请先在头歌官网完成账号绑定，再登录")
		return
	}
	if errors.Is(err, educoder.ErrLoginExamRestricted) {
		s.writeError(w, requestID, http.StatusForbidden, "SMS_RESTRICTED", "头歌账号有登录限制，请先在官网处理")
		return
	}
	if err != nil || user == nil || user.Login == "" || user.UserID <= 0 {
		s.writeError(w, requestID, http.StatusUnauthorized, "AUTH_FAILED", "手机号或验证码不正确，或验证码已失效")
		return
	}
	s.completeLogin(w, r, requestID, client, user)
}

func validLoginPhone(phone string) bool {
	phone = strings.TrimSpace(phone)
	if len(phone) != 11 || phone[0] != '1' {
		return false
	}
	for _, digit := range phone {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func (s *Server) completeLogin(w http.ResponseWriter, r *http.Request, requestID string, client EducoderClient, user *educoder.User) string {
	ctx := r.Context()
	principal, ok := s.loginPrincipal(ctx, w, requestID, user)
	if !ok {
		return ""
	}
	if old, err := r.Cookie(SessionCookieName); err == nil {
		s.store.Delete(old.Value)
	}
	sessionID, err := s.startSession(ctx, client, *user, principal)
	if err != nil {
		s.writeError(w, requestID, http.StatusInternalServerError, "SESSION_CREATE_FAILED", "创建会话失败")
		return ""
	}
	s.setSessionCookie(w, sessionID)
	s.writeJSON(w, requestID, http.StatusOK, map[string]any{"status": "succeeded", "user": toUserDTO(*user), "platform": principalDTO(principal)})
	return sessionID
}

// startSession opens the session of an account that has just signed in and
// does what follows every sign-in: the login hook, and the scan for answers
// the account has already passed.
func (s *Server) startSession(ctx context.Context, client EducoderClient, user educoder.User, principal Principal) (string, error) {
	sessionID, err := s.store.createPrincipal(client, user, resolveAvatarKey(ctx, client, user), principal)
	if err != nil {
		return "", err
	}
	if s.config.OnLogin != nil {
		s.config.OnLogin(client, user)
	}
	if s.config.ResumeStoppedJobs {
		if session, ok := s.store.Get(sessionID); ok {
			s.resumeStoppedJobs(ctx, session)
		}
	}
	if s.jobs != nil && s.jobs.collect != nil {
		s.enqueueLoginCollection(ctx, client, sessionJobOwner(Session{User: user, Principal: principal}))
	}
	return sessionID, nil
}

// ResumeSession opens a session, as a sign-in would, for a client whose
// sign-in was restored from an earlier run (the desktop client remembers
// it), and returns the cookie that carries the session. Only the
// single-user build resumes sessions; hosted sessions start at a sign-in.
func (s *Server) ResumeSession(ctx context.Context, client EducoderClient, user educoder.User) (*http.Cookie, error) {
	if client == nil || strings.TrimSpace(user.Login) == "" {
		return nil, errors.New("web: nothing to resume")
	}
	principal, err := s.resumePrincipal(ctx, user)
	if err != nil {
		return nil, err
	}
	sessionID, err := s.startSession(ctx, client, user, principal)
	if err != nil {
		return nil, err
	}
	return s.sessionCookie(sessionID), nil
}
