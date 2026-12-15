package localapp

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/web"
)

// Saved accounts.
//
// Every Educoder account that signs in on this computer is listed on the
// sign-in page and under the account button, the last one used first, as a
// QQ-style login window lists them: its name and what the student typed to
// sign in, a phone number mostly. With each sign-in the student chooses what
// else is kept:
//
//   - remember the password (password sign-ins only): choosing the account
//     fills in its password, and switching to it takes no typing;
//   - sign in automatically: when the program starts, the last account used
//     signs in by itself, without a password typed or a button pressed.
//
// Either choice also keeps the sign-in itself, Educoder's cookies, which the
// account tries before its password, so that a switch does not sign in anew
// each time. An account without a remembered password signs in on the
// sign-in page with its password, a code or a scan, and the window leaving it
// drops its cookies; signing out also turns its automatic sign-in off.
// Educoder decides whether what is kept still works: a sign-in it turns down
// is dropped, and so is a remembered password it turns down.
//
// Passwords and cookies are credentials, so the whole list is sealed with
// AES-256-GCM under a random key kept in the system keychain; the sealed file
// in the data directory is useless without it. Without a keychain nothing is
// kept. Deleting an account from the list deletes all of it, and an empty
// list deletes the file and its key.

const (
	accountsFile = "accounts.bin"
	// legacyLoginFile is the one remembered sign-in of versions before
	// 0.1.215, which becomes the list's first account.
	legacyLoginFile = "login.bin"
	loginKeySecret  = "login-key"
	loginKeyBytes   = 32
	// maxAccounts bounds the list; the account used longest ago goes first.
	maxAccounts = 20
	// resumeTimeout bounds asking Educoder about a kept sign-in or password.
	resumeTimeout = 15 * time.Second
)

// The seals bind each sealed file to its purpose.
var (
	accountsSealLabel = []byte("TougeMom saved accounts v1")
	legacySealLabel   = []byte("TougeMom remembered sign-in v1")
)

// How an account signed in last.
const (
	wayPassword = "password"
	waySMS      = "sms"
	wayWechat   = "wechat"
)

// The headers by which the page tells, with each sign-in request, what the
// student chose to keep: "1" or "0". Without them nothing beyond the list
// entry is kept but the automatic sign-in, which was the earlier behaviour.
const (
	rememberPasswordHeader = "X-Remember-Password"
	autoSignInHeader       = "X-Auto-Sign-In"
)

// What POST /api/local/resume reports.
const (
	resumeNone        = "none"        // no account signs in by itself
	resumeSignedIn    = "signed_in"   // the window is signed in already
	resumeResumed     = "resumed"     // the last account signed in by itself
	resumeExpired     = "expired"     // Educoder turned down what was kept
	resumeUnreachable = "unreachable" // Educoder could not be asked; all is kept
)

// savedAccount is one account of the sealed list.
type savedAccount struct {
	User    educoder.User `json:"user"`
	BaseURL string        `json:"base_url"`
	// Account is what the student typed to sign in, shown in the list: a
	// phone number, an email or a student number. It is empty while unknown:
	// for an account that has signed in only by WeChat scan, or that the
	// sign-in of an earlier version became, which kept no account.
	Account string `json:"account,omitempty"`
	// Way is how the account signed in last: password, sms or wechat.
	Way string `json:"way,omitempty"`
	// Password is the remembered password, and PasswordLogin the account it
	// signs in with.
	Password      string `json:"password,omitempty"`
	PasswordLogin string `json:"password_login,omitempty"`
	// Auto signs the account in when the program starts, if it was the last
	// one used.
	Auto bool `json:"auto,omitempty"`
	// Cookies is the sign-in, kept while Password or Auto is.
	Cookies []educoder.SavedCookie `json:"cookies,omitempty"`
	UsedAt  time.Time              `json:"used_at"`
}

// keeps reports whether the student chose to keep the account's sign-in.
func (s *savedAccount) keeps() bool { return s.Password != "" || s.Auto }

type accountBook struct {
	// Accounts holds the last one used first.
	Accounts []savedAccount `json:"accounts"`
}

func (b *accountBook) find(id string) int {
	return slices.IndexFunc(b.Accounts, func(s savedAccount) bool { return accountID(s.User) == id })
}

// front moves the account to the head of the list, adding it if new, and
// returns it.
func (b *accountBook) front(user educoder.User) *savedAccount {
	entry := savedAccount{User: user}
	if i := b.find(accountID(user)); i >= 0 {
		entry = b.Accounts[i]
		b.Accounts = slices.Delete(b.Accounts, i, i+1)
	}
	b.Accounts = slices.Insert(b.Accounts, 0, entry)
	if len(b.Accounts) > maxAccounts {
		b.Accounts = b.Accounts[:maxAccounts]
	}
	return &b.Accounts[0]
}

// accountID names an account by its Educoder user ID, which never changes.
func accountID(user educoder.User) string {
	if user.UserID > 0 {
		return strconv.FormatInt(user.UserID, 10)
	}
	return "login:" + strings.ToLower(strings.TrimSpace(user.Login))
}

// displayName is the name the pages show, as the service resolves it.
func displayName(user educoder.User) string {
	for _, value := range []string{user.RealName, user.Name, user.Login} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// loginState is the list of saved accounts the App keeps.
type loginState struct {
	mu sync.Mutex
	// book is the list, read from the sealed file on first use.
	book   accountBook
	loaded bool
	// written is what was sealed last, so an unchanged list is not written
	// again.
	written [sha256.Size]byte

	attemptMu sync.Mutex
	attempt   *resumeAttempt // under way
}

type resumeAttempt struct {
	done    chan struct{}
	outcome string
}

// remembering reports whether anything can be kept: the key needs a keychain.
func (a *App) remembering() bool { return a.secrets.Kind() == "keychain" }

// signedIn follows every sign-in, a resumed one included: the shared bank
// learns whose names to keep out of shared answers.
func (a *App) signedIn(_ web.EducoderClient, user educoder.User) {
	if a.cloud != nil {
		a.cloud.AddIdentity(user.Login, user.RealName, user.Name, strconv.FormatInt(user.UserID, 10))
	}
}

// current returns the window's sign-in.
func (a *App) current() (*educoder.Client, educoder.User, bool) {
	session, ok := a.server.Store().Get(a.window.cookie(web.SessionCookieName))
	if !ok {
		return nil, educoder.User{}, false
	}
	client, _ := session.Client.(*educoder.Client)
	return client, session.User, client != nil
}

// windowSignedIn reports whether the window holds a live session.
func (a *App) windowSignedIn() bool {
	_, ok := a.server.Store().Get(a.window.cookie(web.SessionCookieName))
	return ok
}

// bookLocked returns the list, reading it on first use; ok is false while the
// keychain does not answer, so that nothing is written over a list that could
// not be read.
func (a *App) bookLocked() (*accountBook, bool) {
	if a.login.loaded {
		return &a.login.book, true
	}
	if !a.remembering() {
		a.login.loaded = true
		return &a.login.book, true
	}
	book, migrated, ok := a.readBook()
	if !ok {
		return nil, false
	}
	a.login.book, a.login.loaded = book, true
	if migrated {
		if a.saveBookLocked() {
			a.removeFile(legacyLoginFile)
		}
	}
	return &a.login.book, true
}

// readBook opens the sealed list, or the one sign-in an earlier version kept
// (migrated). What cannot be opened (its key is gone, or the file is damaged)
// is deleted; ok is false only when the keychain did not answer, and the file
// is then kept for another try.
func (a *App) readBook() (book accountBook, migrated, ok bool) {
	name, label := accountsFile, accountsSealLabel
	sealed, err := os.ReadFile(filepath.Join(a.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		name, label = legacyLoginFile, legacySealLabel
		sealed, err = os.ReadFile(filepath.Join(a.dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return accountBook{}, false, true
		}
	}
	if err != nil {
		a.logf("没能读取保存的账号：%v", err)
		return accountBook{}, false, false
	}
	key, err := a.loginKey(false)
	if err != nil {
		a.logf("没能读取保存的账号：%v", err)
		return accountBook{}, false, false
	}
	var plain []byte
	if key != nil {
		if aead, err := loginAEAD(key); err == nil {
			plain, _ = aead.Open(nil, nil, sealed, label)
		}
	}
	if plain != nil && name == accountsFile && json.Unmarshal(plain, &book) == nil {
		book.Accounts = slices.DeleteFunc(book.Accounts, func(s savedAccount) bool {
			return s.BaseURL != a.educoderURL || accountID(s.User) == "login:"
		})
		for i := range book.Accounts {
			// Versions 0.1.215 and 0.1.216 showed Educoder's login for the
			// account an earlier sign-in became, which no student types.
			if entry := &book.Accounts[i]; entry.Way == "" && entry.Account == entry.User.Login {
				entry.Account = ""
			}
		}
		return book, false, true
	}
	var legacy struct {
		BaseURL string                 `json:"base_url"`
		User    educoder.User          `json:"user"`
		Cookies []educoder.SavedCookie `json:"cookies"`
	}
	if plain != nil && name == legacyLoginFile && json.Unmarshal(plain, &legacy) == nil {
		book = accountBook{}
		if legacy.BaseURL == a.educoderURL && len(legacy.Cookies) > 0 && accountID(legacy.User) != "login:" {
			// It signed in by itself; it still does.
			book.Accounts = []savedAccount{{User: legacy.User, BaseURL: legacy.BaseURL, Auto: true, Cookies: legacy.Cookies, UsedAt: time.Now()}}
		}
		return book, true, true
	}
	a.removeFile(name)
	if err := a.secrets.Delete(loginKeySecret); err != nil {
		a.logf("没能删除保存账号的钥匙：%v", err)
	}
	return accountBook{}, false, true
}

// saveBookLocked seals the list when it changed since the last save; an empty
// list deletes the file and its key. It reports whether the list on disk is
// now the one in memory.
func (a *App) saveBookLocked() bool {
	if !a.remembering() || !a.login.loaded {
		return false
	}
	if len(a.login.book.Accounts) == 0 {
		a.login.written = [sha256.Size]byte{}
		a.removeFile(accountsFile)
		if err := a.secrets.Delete(loginKeySecret); err != nil {
			a.logf("没能删除保存账号的钥匙：%v", err)
			return false
		}
		return true
	}
	plain, err := json.Marshal(a.login.book)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(plain)
	if sum == a.login.written {
		return true
	}
	key, err := a.loginKey(true)
	if err == nil {
		var aead cipher.AEAD
		if aead, err = loginAEAD(key); err == nil {
			err = writePrivateFile(a.dir, accountsFile, aead.Seal(nil, nil, plain, accountsSealLabel))
		}
	}
	if err != nil {
		a.logf("没能保存账号：%v", err)
		return false
	}
	a.login.written = sum
	return true
}

func (a *App) removeFile(name string) {
	if err := os.Remove(filepath.Join(a.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logf("没能删除 %s：%v", name, err)
	}
}

// loginKey returns the sealing key from the keychain; with create, a missing
// one is made. Without create, a missing key is nil.
func (a *App) loginKey(create bool) ([]byte, error) {
	stored, err := a.secrets.Get(loginKeySecret)
	if err != nil {
		return nil, errors.New("读取钥匙串失败")
	}
	if key, err := base64.StdEncoding.DecodeString(stored); err == nil && len(key) == loginKeyBytes {
		return key, nil
	}
	if !create {
		return nil, nil
	}
	key := make([]byte, loginKeyBytes)
	rand.Read(key)
	if err := a.secrets.Set(loginKeySecret, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, errors.New("保存到系统钥匙串失败")
	}
	return key, nil
}

func loginAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// signInChoice is what the student chose for one sign-in on the sign-in page.
type signInChoice struct {
	Way     string
	Account string
	// Password is set only when it is to be remembered.
	Password         string
	RememberPassword bool
	Auto             bool
}

// signInChoiceOf reads the choice that comes with a request that may sign the
// window in: the headers, and from the body of a password or code sign-in the
// account typed and, to be remembered, the password. The body is put back
// for the service to read.
func signInChoiceOf(r *http.Request) (signInChoice, bool) {
	var choice signInChoice
	switch r.URL.Path {
	case "/api/auth/login":
		choice.Way = wayPassword
	case "/api/auth/sms/login":
		choice.Way = waySMS
	case "/api/auth/wechat/poll":
		choice.Way = wayWechat
	default:
		return choice, false
	}
	if r.Method != http.MethodPost {
		return choice, false
	}
	choice.RememberPassword = choice.Way == wayPassword && r.Header.Get(rememberPasswordHeader) == "1"
	choice.Auto = r.Header.Get(autoSignInHeader) != "0"
	if choice.Way == wayWechat || r.Body == nil {
		return choice, true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Phone    string `json:"phone"`
	}
	if err != nil || json.Unmarshal(raw, &input) != nil {
		return choice, true // the service turns the body down
	}
	if choice.Way == waySMS {
		choice.Account = strings.TrimSpace(input.Phone)
		return choice, true
	}
	choice.Account = strings.TrimSpace(input.Login)
	if choice.RememberPassword {
		choice.Password = input.Password
	}
	return choice, true
}

// keepSignIn records a sign-in the student made on the sign-in page, with
// what they chose to keep.
func (a *App) keepSignIn(client *educoder.Client, user educoder.User, choice signInChoice) {
	if !a.remembering() {
		return
	}
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return
	}
	entry := book.front(user)
	entry.User, entry.BaseURL, entry.UsedAt, entry.Way = user, a.educoderURL, time.Now(), choice.Way
	if choice.Account != "" {
		entry.Account = choice.Account
	}
	if choice.Way == wayPassword {
		entry.Password, entry.PasswordLogin = "", ""
		if choice.RememberPassword && choice.Password != "" {
			entry.Password, entry.PasswordLogin = choice.Password, choice.Account
		}
	}
	entry.Auto = choice.Auto
	entry.Cookies = nil
	if entry.keeps() {
		entry.Cookies = client.SessionCookies()
	}
	a.saveBookLocked()
}

// saveLogin keeps the window's sign-in as Educoder last renewed it, when the
// student chose to keep it.
func (a *App) saveLogin() {
	client, user, ok := a.current()
	if !ok || !a.remembering() {
		return
	}
	cookies := client.SessionCookies()
	if len(cookies) == 0 {
		return
	}
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return
	}
	if i := book.find(accountID(user)); i >= 0 && book.Accounts[i].keeps() {
		book.Accounts[i].Cookies = cookies
		a.saveBookLocked()
	}
}

// unkeep is what signing out does to the account: it no longer signs in by
// itself, and its sign-in is kept only with a remembered password.
func (a *App) unkeep(client *educoder.Client, user educoder.User) {
	if !a.remembering() {
		return
	}
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return
	}
	i := book.find(accountID(user))
	if i < 0 {
		return
	}
	entry := &book.Accounts[i]
	entry.Auto = false
	entry.Cookies = nil
	if entry.keeps() && client != nil {
		entry.Cookies = client.SessionCookies()
	}
	a.saveBookLocked()
}

// leave signs the window out of its account without signing the account out,
// so that another can sign in. An account with a remembered password keeps
// its sign-in for switching back; one without signs in again with its
// password, so its sign-in is dropped. Its automatic sign-in stays as chosen.
func (a *App) leave() {
	a.saveLogin()
	if _, user, ok := a.current(); ok {
		a.leftBehind(user)
	}
	if id := a.window.cookie(web.SessionCookieName); id != "" {
		a.server.Store().Delete(id)
		a.window.dropCookie(web.SessionCookieName)
	}
}

// leftBehind is what the window leaving an account for another does to it:
// without a remembered password it signs in again with its password, so its
// sign-in is not kept.
func (a *App) leftBehind(user educoder.User) {
	if !a.remembering() {
		return
	}
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return
	}
	if i := book.find(accountID(user)); i >= 0 && book.Accounts[i].Password == "" && len(book.Accounts[i].Cookies) > 0 {
		book.Accounts[i].Cookies = nil
		a.saveBookLocked()
	}
}

// The outcomes of signing in with what is kept for an account.
const (
	useSignedIn    = "signed_in"
	useNeedsInput  = "needs_input" // nothing kept works: the student signs in
	useUnreachable = "unreachable" // Educoder could not be asked
	useMissing     = "missing"     // no such account in the list
)

// Why nothing kept worked.
const (
	keptNothing  = "nothing"  // nothing is kept for the account
	keptExpired  = "expired"  // Educoder turned the kept sign-in down
	keptPassword = "password" // Educoder turned the remembered password down
)

// accountChange is what the student changed about an account as it signs in
// from the list. ForgetPassword forgets the password once the account has
// signed in, with it if need be, as a QQ-style window does when the student
// unticks "remember password" on a filled-in password.
type accountChange struct {
	ForgetPassword bool
	Auto           *bool
}

// useAccount signs the window in as a saved account with what is kept for it:
// its sign-in while Educoder accepts it, else its remembered password. On
// success the window leaves the account it was signed in with.
func (a *App) useAccount(ctx context.Context, id string, change accountChange) (outcome, why string) {
	a.login.mu.Lock()
	book, ok := a.bookLocked()
	if !ok {
		a.login.mu.Unlock()
		return useUnreachable, ""
	}
	i := book.find(id)
	if i < 0 {
		a.login.mu.Unlock()
		return useMissing, ""
	}
	entry := book.Accounts[i]
	a.login.mu.Unlock()

	why = keptNothing
	var client *educoder.Client
	var user *educoder.User
	if len(entry.Cookies) > 0 {
		resumed, account, err := educoder.Resume(ctx, a.educoderURL, entry.Cookies, entry.User)
		switch {
		case err == nil:
			client, user = resumed, account
		case errors.Is(err, educoder.ErrSessionExpired):
			why = keptExpired
			a.dropKept(id, false)
		default:
			a.logf("没能用保存的登录状态登录：暂时连不上头歌")
			return useUnreachable, ""
		}
	}
	if client == nil && entry.Password != "" {
		fresh := educoder.New(a.educoderURL)
		account, err := fresh.Login(ctx, entry.PasswordLogin, entry.Password)
		switch {
		case err == nil:
			client, user = fresh, account
		case passwordRefused(err):
			why = keptPassword
			a.dropKept(id, true)
		default:
			a.logf("没能用记住的密码登录：暂时连不上头歌")
			return useUnreachable, ""
		}
	}
	if client == nil {
		if change.ForgetPassword {
			a.dropKept(id, true)
		}
		return useNeedsInput, why
	}
	cookie, err := a.server.ResumeSession(ctx, client, *user)
	if err != nil {
		a.logf("没能登录保存的账号：%v", err)
		return useUnreachable, ""
	}
	a.saveLogin() // the account the window leaves
	if _, left, ok := a.current(); ok && accountID(left) != id {
		a.leftBehind(left)
	}
	if old := a.window.cookie(web.SessionCookieName); old != "" && old != cookie.Value {
		a.server.Store().Delete(old)
	}
	a.window.setCookie(cookie.Name, cookie.Value)

	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	if book, ok = a.bookLocked(); ok {
		kept := book.front(*user)
		kept.User, kept.BaseURL, kept.UsedAt = *user, a.educoderURL, time.Now()
		if change.ForgetPassword {
			kept.Password, kept.PasswordLogin = "", ""
		}
		if change.Auto != nil {
			kept.Auto = *change.Auto
		}
		kept.Cookies = nil
		if kept.keeps() {
			kept.Cookies = client.SessionCookies()
		}
		a.saveBookLocked()
	}
	return useSignedIn, ""
}

// dropKept forgets the account's kept sign-in and, with password, its
// remembered password, which Educoder turned down.
func (a *App) dropKept(id string, password bool) {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return
	}
	if i := book.find(id); i >= 0 {
		book.Accounts[i].Cookies = nil
		if password {
			book.Accounts[i].Password, book.Accounts[i].PasswordLogin = "", ""
		}
		a.saveBookLocked()
	}
}

// passwordRefused tells Educoder's answer to a wrong password from a failure
// to reach it.
func passwordRefused(err error) bool {
	var status *educoder.APIStatusError
	var login *educoder.LoginError
	var reply *educoder.HTTPStatusError
	return errors.As(err, &status) || errors.As(err, &login) ||
		errors.As(err, &reply) && (reply.Status == http.StatusUnauthorized || reply.Status == http.StatusForbidden)
}

// forgetAccount deletes an account from the list with all that is kept for
// it. A window signed in with it stays signed in.
func (a *App) forgetAccount(id string) bool {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return false
	}
	i := book.find(id)
	if i < 0 {
		return true
	}
	book.Accounts = slices.Delete(book.Accounts, i, i+1)
	return a.saveBookLocked()
}

// updateAccount changes what is kept for an account after its sign-in: the
// automatic sign-in, and forgetting its password.
func (a *App) updateAccount(id string, change accountChange) bool {
	client, user, signed := a.current()
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	book, ok := a.bookLocked()
	if !ok {
		return false
	}
	i := book.find(id)
	if i < 0 {
		return false
	}
	entry := &book.Accounts[i]
	if change.ForgetPassword {
		entry.Password, entry.PasswordLogin = "", ""
	}
	if change.Auto != nil {
		entry.Auto = *change.Auto
	}
	if !entry.keeps() {
		entry.Cookies = nil
	} else if signed && accountID(user) == id {
		entry.Cookies = client.SessionCookies()
	}
	return a.saveBookLocked()
}

// accountView is an account as the pages list it. It shows what is kept,
// never the password or the cookies.
type accountView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Account is what the student types to sign in; empty while unknown.
	Account string `json:"account"`
	Login   string `json:"login"`
	Way     string `json:"way,omitempty"`
	// Password is set when the password is remembered, Session when the
	// sign-in is kept.
	Password bool `json:"password"`
	Session  bool `json:"session"`
	Auto     bool `json:"auto"`
	// Current is the window's account.
	Current bool `json:"current"`
}

func (a *App) accountViews() []accountView {
	_, user, signed := a.current()
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	views := []accountView{}
	book, ok := a.bookLocked()
	if !ok {
		return views
	}
	for _, entry := range book.Accounts {
		id := accountID(entry.User)
		views = append(views, accountView{
			ID: id, Name: displayName(entry.User), Account: entry.Account, Login: entry.User.Login, Way: entry.Way,
			Password: entry.Password != "", Session: len(entry.Cookies) > 0, Auto: entry.Auto,
			Current: signed && accountID(user) == id,
		})
	}
	return views
}

// resume signs the window in with the last account used, when it signs in by
// itself. One attempt runs at a time; a call while one is under way waits for
// its outcome.
func (a *App) resume(ctx context.Context) string {
	a.login.attemptMu.Lock()
	attempt := a.login.attempt
	if attempt == nil {
		attempt = &resumeAttempt{done: make(chan struct{})}
		a.login.attempt = attempt
		go func() {
			attempt.outcome = a.tryResume()
			a.login.attemptMu.Lock()
			a.login.attempt = nil
			a.login.attemptMu.Unlock()
			close(attempt.done)
		}()
	}
	a.login.attemptMu.Unlock()
	select {
	case <-attempt.done:
		return attempt.outcome
	case <-ctx.Done():
		return resumeUnreachable
	}
}

// waitResume lets an attempt under way finish first, so that a sign-in or
// sign-out the student starts comes after it and has the last word.
func (a *App) waitResume(ctx context.Context) {
	a.login.attemptMu.Lock()
	attempt := a.login.attempt
	a.login.attemptMu.Unlock()
	if attempt == nil {
		return
	}
	select {
	case <-attempt.done:
	case <-ctx.Done():
	}
}

func (a *App) tryResume() string {
	if a.windowSignedIn() {
		return resumeSignedIn
	}
	if !a.remembering() {
		return resumeNone
	}
	a.login.mu.Lock()
	book, ok := a.bookLocked()
	id := ""
	if ok && len(book.Accounts) > 0 && book.Accounts[0].Auto {
		id = accountID(book.Accounts[0].User)
	}
	a.login.mu.Unlock()
	if id == "" {
		return resumeNone
	}
	ctx, cancel := context.WithTimeout(a.life, resumeTimeout)
	defer cancel()
	switch outcome, why := a.useAccount(ctx, id, accountChange{}); {
	case outcome == useSignedIn:
		return resumeResumed
	case outcome == useUnreachable:
		return resumeUnreachable
	case outcome == useNeedsInput && why != keptNothing:
		return resumeExpired
	default:
		return resumeNone
	}
}

// handleUseAccount signs the window in as a saved account
// (POST /api/local/accounts/use) with what is kept for it. When nothing kept
// works, the window leaves the account it was signed in with and the page
// asks the student to sign in as the chosen one.
func (a *App) handleUseAccount(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID             string `json:"id"`
		ForgetPassword bool   `json:"forget_password"`
		Auto           *bool  `json:"auto"`
	}
	if err := decodeJSON(r, &input); err != nil || input.ID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	a.waitResume(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 2*resumeTimeout)
	defer cancel()
	outcome, why := a.useAccount(ctx, input.ID, accountChange{ForgetPassword: input.ForgetPassword, Auto: input.Auto})
	switch outcome {
	case useSignedIn:
		writeJSON(w, http.StatusOK, map[string]string{"status": useSignedIn})
	case useNeedsInput:
		a.leave()
		switch why {
		case keptExpired:
			writeError(w, http.StatusConflict, "SIGN_IN_EXPIRED", "这个账号的登录已经失效，请重新登录")
		case keptPassword:
			writeError(w, http.StatusConflict, "PASSWORD_REFUSED", "记住的密码登录不上了，可能改过密码，请重新输入")
		default:
			writeError(w, http.StatusConflict, "SIGN_IN_NEEDED", "这个账号需要重新登录")
		}
	case useMissing:
		writeError(w, http.StatusNotFound, "ACCOUNT_NOT_FOUND", "这个账号已经从列表里删掉了")
	default:
		writeError(w, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE", "暂时连不上头歌，请稍后再试")
	}
}

// handleLeave signs the window out of its account so that another can sign
// in (POST /api/local/accounts/leave); what is kept for the account stays.
func (a *App) handleLeave(w http.ResponseWriter, r *http.Request) {
	var input struct{}
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	a.waitResume(r.Context())
	a.leave()
	writeJSON(w, http.StatusOK, map[string]string{"status": "signed_out"})
}

// handleForgetAccount deletes an account from the list
// (POST /api/local/accounts/forget) and answers with the settings.
func (a *App) handleForgetAccount(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &input); err != nil || input.ID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	if !a.forgetAccount(input.ID) {
		writeError(w, http.StatusInternalServerError, "ACCOUNTS_SAVE_FAILED", "没能删除这个账号，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, a.view())
}

// handleUpdateAccount changes what is kept for an account
// (POST /api/local/accounts/update) and answers with the settings.
func (a *App) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID             string `json:"id"`
		ForgetPassword bool   `json:"forget_password"`
		Auto           *bool  `json:"auto"`
	}
	if err := decodeJSON(r, &input); err != nil || input.ID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	if !a.updateAccount(input.ID, accountChange{ForgetPassword: input.ForgetPassword, Auto: input.Auto}) {
		writeError(w, http.StatusInternalServerError, "ACCOUNTS_SAVE_FAILED", "没能保存，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, a.view())
}
