package localapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/web"
)

// testKeychain is a keychain for tests: like the system one, it outlives an App.
type testKeychain struct{ Secrets }

func newTestKeychain() testKeychain { return testKeychain{NewMemorySecrets()} }
func (testKeychain) Kind() string   { return "keychain" }
func (k testKeychain) has(name string) bool {
	value, _ := k.Get(name)
	return value != ""
}

type fakeAccount struct {
	id              int64
	login, name, pw string
}

// fakeEducoder signs in two students and accepts the sessions it lists.
type fakeEducoder struct {
	mu       sync.Mutex
	logins   int
	accounts map[string]fakeAccount
	// valid maps each session Educoder accepts to its account's login.
	valid map[string]string
	down  bool
	// hold, when set, keeps user-info requests waiting until it is closed;
	// asked hears of the first one.
	hold  chan struct{}
	asked chan struct{}
}

func newFakeEducoder() *fakeEducoder {
	return &fakeEducoder{
		accounts: map[string]fakeAccount{
			"student01": {4567890, "student01", "学生甲", "secret"},
			"student02": {4567891, "student02", "学生乙", "other-secret"},
		},
		valid: map[string]string{},
	}
}

func (f *fakeEducoder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	hold, asked := f.hold, f.asked
	f.mu.Unlock()
	if hold != nil && r.URL.Path == "/api/users/get_user_info.json" {
		select {
		case asked <- struct{}{}:
		default:
		}
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch {
	case r.URL.Path == "/api/accounts/login.json":
		var input struct{ Login, Password string }
		_ = json.NewDecoder(r.Body).Decode(&input)
		account, ok := f.accounts[input.Login]
		if !ok || input.Password != educoder.EncryptPassword(account.pw) {
			_, _ = io.WriteString(w, `{"status":-2,"message":"密码错误"}`)
			return
		}
		f.logins++
		session := fmt.Sprintf("session-%d", f.logins)
		f.valid[session] = account.login
		http.SetCookie(w, &http.Cookie{Name: "_educoder_session", Value: session, Path: "/"})
		_, _ = fmt.Fprintf(w, `{"user_id":%d,"login":%q,"name":%q}`, account.id, account.login, account.name)
	case r.URL.Path == "/api/users/get_user_info.json":
		if cookie, err := r.Cookie("_educoder_session"); err == nil && f.valid[cookie.Value] != "" {
			account := f.accounts[f.valid[cookie.Value]]
			_, _ = fmt.Fprintf(w, `{"user_id":%d,"login":%q,"real_name":%q,"identity":"student"}`, account.id, account.login, account.name)
			return
		}
		_, _ = io.WriteString(w, `{"status":401,"message":"请登录"}`)
	case strings.HasSuffix(r.URL.Path, "/courses.json"):
		_, _ = io.WriteString(w, `{"count":0,"courses":[]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"status":404}`)
	}
}

func (f *fakeEducoder) set(change func(*fakeEducoder)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// count is the number of password sign-ins Educoder accepted.
func (f *fakeEducoder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins
}

// openSignIn opens a client against the fake Educoder; stop closes it, as
// quitting does.
func openSignIn(t *testing.T, dir string, secrets Secrets, educoder string) (app *App, stop func()) {
	t.Helper()
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html><div id=app></div>"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := Open(Options{DataDir: dir, StaticDir: static, Secrets: secrets, CloudBankURL: "off", EducoderURL: educoder})
	if err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(func() { _ = app.Close(context.Background()) })
	t.Cleanup(stop)
	return app, stop
}

func resumeStatus(t *testing.T, app *App) string {
	t.Helper()
	r := call(t, app, http.MethodPost, "/api/local/resume", "{}", nil)
	var out struct{ Status string }
	if r.Status != http.StatusOK || json.Unmarshal(r.Data, &out) != nil {
		t.Fatalf("resume = %d %s", r.Status, r.Body)
	}
	return out.Status
}

// signIn signs student01 in as the page does without a choice: the account
// signs in by itself, its password is not remembered.
func signIn(t *testing.T, app *App) { signInAs(t, app, "student01", "secret", nil) }

func signInAs(t *testing.T, app *App, login, password string, choice map[string]string) {
	t.Helper()
	body := fmt.Sprintf(`{"login":%q,"password":%q}`, login, password)
	if r := call(t, app, http.MethodPost, "/api/auth/login", body, choice); r.Status != http.StatusOK {
		t.Fatalf("sign-in = %d %s", r.Status, r.Body)
	}
}

func signedInAs(t *testing.T, app *App) string {
	t.Helper()
	r := call(t, app, http.MethodGet, "/api/auth/me", "", nil)
	if r.Status != http.StatusOK {
		return ""
	}
	var out struct {
		User struct{ Name string }
	}
	_ = json.Unmarshal(r.Data, &out)
	return out.User.Name
}

func accountsOf(t *testing.T, app *App) []accountView {
	t.Helper()
	return settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil)).Accounts
}

func useAccount(t *testing.T, app *App, id string) response {
	t.Helper()
	return call(t, app, http.MethodPost, "/api/local/accounts/use", fmt.Sprintf(`{"id":%q}`, id), nil)
}

func leave(t *testing.T, app *App) {
	t.Helper()
	if r := call(t, app, http.MethodPost, "/api/local/accounts/leave", "{}", nil); r.Status != http.StatusOK {
		t.Fatalf("leave = %d %s", r.Status, r.Body)
	}
}

func kept(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, accountsFile))
	return err == nil
}

func errorCode(r response) string {
	if r.Error == nil {
		return ""
	}
	return r.Error.Code
}

func TestTheLastAccountSignsInByItselfUntilItSignsOut(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()

	first, quit := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, first); got != resumeNone {
		t.Fatalf("resume before any sign-in = %q", got)
	}
	signIn(t, first)
	sealed, err := os.ReadFile(filepath.Join(dir, accountsFile))
	if err != nil || !keys.has(loginKeySecret) {
		t.Fatalf("the account was not kept: %v", err)
	}
	for _, clear := range []string{"session-1", "student01", "_educoder_session", "学生甲"} {
		if bytes.Contains(sealed, []byte(clear)) {
			t.Fatalf("the kept list shows %q", clear)
		}
	}
	if got := resumeStatus(t, first); got != resumeSignedIn {
		t.Fatalf("resume while signed in = %q", got)
	}
	// Educoder renews the session while the client runs; quitting keeps the
	// renewed one.
	base, _ := url.Parse(server.URL)
	client, _, ok := first.current()
	if !ok {
		t.Fatal("the window is not signed in")
	}
	client.HTTP.Jar.SetCookies(base, []*http.Cookie{{Name: "_educoder_session", Value: "renewed", Path: "/"}})
	service.set(func(f *fakeEducoder) { f.valid = map[string]string{"renewed": "student01"} })
	quit()

	second, quit := openSignIn(t, dir, keys, server.URL)
	if signedInAs(t, second) != "" {
		t.Fatal("signed in before the account signed in by itself")
	}
	if got := resumeStatus(t, second); got != resumeResumed {
		t.Fatalf("resume = %q", got)
	}
	if got := signedInAs(t, second); got != "学生甲" {
		t.Fatalf("signed in as %q", got)
	}
	if service.count() != 1 {
		t.Fatal("the password was asked for again")
	}
	accounts := accountsOf(t, second)
	if len(accounts) != 1 || accounts[0].ID != "4567890" || accounts[0].Name != "学生甲" || accounts[0].Account != "student01" || accounts[0].Way != wayPassword ||
		!accounts[0].Current || !accounts[0].Auto || !accounts[0].Session || accounts[0].Password {
		t.Fatalf("accounts = %+v", accounts)
	}
	if r := call(t, second, http.MethodPost, "/api/auth/logout", "", nil); r.Status != http.StatusOK {
		t.Fatalf("sign-out = %d %s", r.Status, r.Body)
	}
	// Signing out keeps the account in the list, but not its sign-in.
	accounts = accountsOf(t, second)
	if len(accounts) != 1 || accounts[0].Current || accounts[0].Auto || accounts[0].Session {
		t.Fatalf("accounts after signing out = %+v", accounts)
	}
	quit()

	third, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, third); got != resumeNone || signedInAs(t, third) != "" {
		t.Fatalf("resume after signing out = %q", got)
	}
	if r := useAccount(t, third, "4567890"); r.Status != http.StatusConflict || errorCode(r) != "SIGN_IN_NEEDED" {
		t.Fatalf("signing in from the list after signing out = %d %s", r.Status, r.Body)
	}
}

func TestARememberedPasswordSignsInUntilEducoderTurnsItDown(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	app, quit := openSignIn(t, dir, keys, server.URL)
	signInAs(t, app, "student01", "secret", map[string]string{rememberPasswordHeader: "1", autoSignInHeader: "0"})
	sealed, _ := os.ReadFile(filepath.Join(dir, accountsFile))
	if bytes.Contains(sealed, []byte("secret")) {
		t.Fatal("the kept list shows the password")
	}
	accounts := accountsOf(t, app)
	if len(accounts) != 1 || !accounts[0].Password || accounts[0].Auto || !accounts[0].Session {
		t.Fatalf("accounts = %+v", accounts)
	}
	quit()

	// The account does not sign in by itself. From the list it signs in with
	// its kept sign-in, then, once Educoder has ended that, with its password.
	again, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, again); got != resumeNone {
		t.Fatalf("resume of an account that does not sign in by itself = %q", got)
	}
	if r := useAccount(t, again, "4567890"); r.Status != http.StatusOK || signedInAs(t, again) != "学生甲" || service.count() != 1 {
		t.Fatalf("signing in with the kept sign-in = %d %s, %d password sign-ins", r.Status, r.Body, service.count())
	}
	leave(t, again)
	service.set(func(f *fakeEducoder) { f.valid = map[string]string{} })
	if r := useAccount(t, again, "4567890"); r.Status != http.StatusOK || signedInAs(t, again) != "学生甲" || service.count() != 2 {
		t.Fatalf("signing in with the remembered password = %d %s, %d password sign-ins", r.Status, r.Body, service.count())
	}
	// The student changed the password on Educoder: the remembered one is
	// forgotten, and the page asks for the new one.
	leave(t, again)
	service.set(func(f *fakeEducoder) {
		f.valid = map[string]string{}
		account := f.accounts["student01"]
		account.pw = "changed"
		f.accounts["student01"] = account
	})
	if r := useAccount(t, again, "4567890"); r.Status != http.StatusConflict || errorCode(r) != "PASSWORD_REFUSED" || signedInAs(t, again) != "" {
		t.Fatalf("signing in with a changed password = %d %s", r.Status, r.Body)
	}
	if accounts = accountsOf(t, again); len(accounts) != 1 || accounts[0].Password || accounts[0].Session {
		t.Fatalf("accounts after Educoder turned the password down = %+v", accounts)
	}
}

func TestSwitchingTakesARememberedPasswordAndAsksForAnyOther(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	app, _ := openSignIn(t, t.TempDir(), newTestKeychain(), server.URL)
	// 学生甲 remembers the password; 学生乙 only signs in by itself.
	signInAs(t, app, "student01", "secret", map[string]string{rememberPasswordHeader: "1", autoSignInHeader: "0"})
	leave(t, app)
	if signedInAs(t, app) != "" {
		t.Fatal("still signed in after leaving the account")
	}
	signInAs(t, app, "student02", "other-secret", nil)
	accounts := accountsOf(t, app)
	if len(accounts) != 2 || accounts[0].Name != "学生乙" || !accounts[0].Current || accounts[1].Name != "学生甲" || accounts[1].Current || !accounts[1].Password || !accounts[1].Session {
		t.Fatalf("accounts = %+v", accounts)
	}
	// Switching to 学生甲 takes its kept sign-in, without signing in anew.
	logins := service.count()
	if r := useAccount(t, app, accounts[1].ID); r.Status != http.StatusOK || signedInAs(t, app) != "学生甲" || service.count() != logins {
		t.Fatalf("switching = %d %s", r.Status, r.Body)
	}
	if app.server.Store().Len() != 1 {
		t.Fatal("the account the window left still has a session")
	}
	// 学生乙 remembers no password and is no longer the last account used, so
	// its sign-in was dropped, and switching back asks for the password; it
	// still signs in by itself once it is the last account used again.
	if accounts = accountsOf(t, app); accounts[0].Name != "学生甲" || !accounts[0].Current || accounts[1].Current || accounts[1].Session || !accounts[1].Auto {
		t.Fatalf("accounts after switching = %+v", accounts)
	}
	if r := useAccount(t, app, accounts[1].ID); r.Status != http.StatusConflict || errorCode(r) != "SIGN_IN_NEEDED" || signedInAs(t, app) != "" {
		t.Fatalf("switching back = %d %s", r.Status, r.Body)
	}
	if r := useAccount(t, app, "4567899"); r.Status != http.StatusNotFound || signedInAs(t, app) != "" {
		t.Fatalf("switching to an account not in the list = %d %s", r.Status, r.Body)
	}
}

// The window leaving an account to sign in as another keeps what is kept for
// it: until another account signs in, it is still the last one used, and
// signs in by itself at the next start without a remembered password.
func TestLeavingAnAccountKeepsItsAutomaticSignIn(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	first, quit := openSignIn(t, dir, keys, server.URL)
	signIn(t, first)
	// The student goes to sign in as another account, then quits instead.
	leave(t, first)
	if accounts := accountsOf(t, first); len(accounts) != 1 || accounts[0].Current || !accounts[0].Session || !accounts[0].Auto {
		t.Fatalf("accounts after leaving = %+v", accounts)
	}
	quit()

	second, quit := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, second); got != resumeResumed || signedInAs(t, second) != "学生甲" || service.count() != 1 {
		t.Fatalf("resume after leaving = %q, %d password sign-ins", got, service.count())
	}
	// Another account signs in: 学生甲, without a remembered password, signs
	// in with it again, and the next start signs in nobody by itself.
	leave(t, second)
	signInAs(t, second, "student02", "other-secret", map[string]string{autoSignInHeader: "0"})
	if accounts := accountsOf(t, second); len(accounts) != 2 || accounts[0].Name != "学生乙" || accounts[1].Name != "学生甲" || accounts[1].Session {
		t.Fatalf("accounts after another signed in = %+v", accounts)
	}
	quit()
	third, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, third); got != resumeNone || signedInAs(t, third) != "" {
		t.Fatalf("resume after another account signed in = %q", got)
	}
}

func TestUntickingRememberPasswordSignsInWithItOnceMore(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	app, _ := openSignIn(t, t.TempDir(), newTestKeychain(), server.URL)
	signInAs(t, app, "student01", "secret", map[string]string{rememberPasswordHeader: "1", autoSignInHeader: "0"})
	leave(t, app)
	// Educoder has ended the kept sign-in: the filled-in password signs in,
	// and is then forgotten.
	service.set(func(f *fakeEducoder) { f.valid = map[string]string{} })
	r := call(t, app, http.MethodPost, "/api/local/accounts/use", `{"id":"4567890","forget_password":true}`, nil)
	if r.Status != http.StatusOK || signedInAs(t, app) != "学生甲" || service.count() != 2 {
		t.Fatalf("signing in while forgetting the password = %d %s, %d password sign-ins", r.Status, r.Body, service.count())
	}
	if accounts := accountsOf(t, app); len(accounts) != 1 || accounts[0].Password || accounts[0].Session {
		t.Fatalf("accounts = %+v", accounts)
	}
}

func TestAnAccountShowsWhatTheStudentTypedNeverEducodersLogin(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	key := make([]byte, loginKeyBytes)
	_, _ = rand.Read(key)
	if err := keys.Set(loginKeySecret, base64.StdEncoding.EncodeToString(key)); err != nil {
		t.Fatal(err)
	}
	// Versions 0.1.215 and 0.1.216 listed the account the sign-in of an
	// earlier version became under Educoder's login.
	plain, _ := json.Marshal(accountBook{Accounts: []savedAccount{
		{User: educoder.User{UserID: 4567890, Login: "student01", Name: "学生甲"}, BaseURL: server.URL, Account: "student01", Auto: true},
		{User: educoder.User{UserID: 4567891, Login: "student02", Name: "学生乙"}, BaseURL: server.URL, Account: "student02", Way: wayPassword},
	}})
	aead, _ := loginAEAD(key)
	if err := os.WriteFile(filepath.Join(dir, accountsFile), aead.Seal(nil, nil, plain, accountsSealLabel), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := openSignIn(t, dir, keys, server.URL)
	if accounts := accountsOf(t, app); len(accounts) != 2 || accounts[0].Account != "" || accounts[1].Account != "student02" {
		t.Fatalf("accounts = %+v", accounts)
	}
	// What the student types to sign in is recorded.
	signIn(t, app)
	if accounts := accountsOf(t, app); accounts[0].Name != "学生甲" || accounts[0].Account != "student01" || accounts[0].Way != wayPassword {
		t.Fatalf("accounts after signing in = %+v", accounts)
	}
}

func TestAnAccountWithNothingKeptAsksForItsPassword(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir := t.TempDir()
	app, _ := openSignIn(t, dir, newTestKeychain(), server.URL)
	signInAs(t, app, "student01", "secret", map[string]string{autoSignInHeader: "0"})
	accounts := accountsOf(t, app)
	if len(accounts) != 1 || accounts[0].Session || accounts[0].Password || accounts[0].Auto || !accounts[0].Current {
		t.Fatalf("accounts = %+v", accounts)
	}
	// Switching to it asks for the password, and the window leaves the
	// account it was signed in with, so the page can ask.
	if r := useAccount(t, app, accounts[0].ID); r.Status != http.StatusConflict || errorCode(r) != "SIGN_IN_NEEDED" || signedInAs(t, app) != "" {
		t.Fatalf("signing in with nothing kept = %d %s", r.Status, r.Body)
	}
}

func TestAnAccountsChoicesCanChangeAndTheAccountBeDeleted(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	app, _ := openSignIn(t, dir, keys, server.URL)
	signIn(t, app)
	update := func(body string) []accountView {
		t.Helper()
		return settingsOf(t, call(t, app, http.MethodPost, "/api/local/accounts/update", body, nil)).Accounts
	}
	if accounts := update(`{"id":"4567890","auto":false}`); accounts[0].Auto || accounts[0].Session {
		t.Fatalf("turning the automatic sign-in off kept the sign-in: %+v", accounts)
	}
	if accounts := update(`{"id":"4567890","auto":true}`); !accounts[0].Auto || !accounts[0].Session {
		t.Fatalf("turning the automatic sign-in on did not keep the sign-in: %+v", accounts)
	}
	// Deleting the last account deletes the file and its key; the window
	// stays signed in, and its sign-in is not kept again.
	if accounts := settingsOf(t, call(t, app, http.MethodPost, "/api/local/accounts/forget", `{"id":"4567890"}`, nil)).Accounts; len(accounts) != 0 || kept(dir) || keys.has(loginKeySecret) {
		t.Fatalf("deleting the account kept %+v", accounts)
	}
	if signedInAs(t, app) != "学生甲" {
		t.Fatal("deleting the account signed the window out")
	}
	app.saveLogin()
	if kept(dir) {
		t.Fatal("the deleted account was kept again")
	}
}

func TestADroppedSignInIsForgottenAndOneEducoderCannotCheckKept(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	first, quit := openSignIn(t, dir, keys, server.URL)
	signIn(t, first)
	quit()

	service.set(func(f *fakeEducoder) { f.down = true })
	second, quit := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, second); got != resumeUnreachable || !accountsOf(t, second)[0].Session {
		t.Fatalf("resume with Educoder down = %q", got)
	}
	// Trying again once Educoder answers works without a restart.
	service.set(func(f *fakeEducoder) { f.down = false })
	if got := resumeStatus(t, second); got != resumeResumed || signedInAs(t, second) != "学生甲" {
		t.Fatalf("second try = %q", got)
	}
	quit()

	service.set(func(f *fakeEducoder) { f.valid = map[string]string{} })
	third, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, third); got != resumeExpired {
		t.Fatalf("resume of an ended sign-in = %q", got)
	}
	if accounts := accountsOf(t, third); len(accounts) != 1 || accounts[0].Session {
		t.Fatalf("the ended sign-in is still kept: %+v", accounts)
	}
	if got := resumeStatus(t, third); got != resumeNone {
		t.Fatalf("an ended sign-in came back: %q", got)
	}
}

func TestASealedListIsUselessWithoutItsKey(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	first, quit := openSignIn(t, dir, keys, server.URL)
	signIn(t, first)
	quit()

	// Another key (the keychain was reset): the file cannot be opened and goes.
	if err := keys.Set(loginKeySecret, base64.StdEncoding.EncodeToString(make([]byte, loginKeyBytes))); err != nil {
		t.Fatal(err)
	}
	second, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, second); got != resumeNone || kept(dir) || len(accountsOf(t, second)) != 0 {
		t.Fatalf("resume with another key = %q, kept %v", got, kept(dir))
	}
}

func TestNothingIsKeptWithoutAKeychain(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir := t.TempDir()
	app, _ := openSignIn(t, dir, NewMemorySecrets(), server.URL)
	signInAs(t, app, "student01", "secret", map[string]string{rememberPasswordHeader: "1"})
	if kept(dir) || len(accountsOf(t, app)) != 0 {
		t.Fatal("kept an account without a keychain")
	}
}

func TestTheSignInOfEarlierVersionsBecomesTheFirstAccount(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	// What versions before 0.1.215 kept: one sign-in's cookies, sealed under
	// the same key.
	key := make([]byte, loginKeyBytes)
	_, _ = rand.Read(key)
	if err := keys.Set(loginKeySecret, base64.StdEncoding.EncodeToString(key)); err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(map[string]any{
		"base_url": server.URL, "user": educoder.User{UserID: 4567890, Login: "student01", Name: "学生甲"},
		"cookies": []educoder.SavedCookie{{Name: "_educoder_session", Value: "old-session"}},
	})
	aead, _ := loginAEAD(key)
	if err := os.WriteFile(filepath.Join(dir, legacyLoginFile), aead.Seal(nil, nil, plain, legacySealLabel), 0o600); err != nil {
		t.Fatal(err)
	}
	service.set(func(f *fakeEducoder) { f.valid = map[string]string{"old-session": "student01"} })
	app, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, app); got != resumeResumed || signedInAs(t, app) != "学生甲" {
		t.Fatalf("resume of the earlier sign-in = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, legacyLoginFile)); !errors.Is(err, os.ErrNotExist) || !kept(dir) {
		t.Fatalf("the earlier file was not replaced: %v", err)
	}
	if accounts := accountsOf(t, app); len(accounts) != 1 || !accounts[0].Auto || !accounts[0].Session || accounts[0].Account != "" || accounts[0].Login != "student01" {
		t.Fatalf("accounts = %+v", accounts)
	}
}

func TestTheSignInChoiceComesWithTheRequest(t *testing.T) {
	request := func(method, path, body string, headers map[string]string) *http.Request {
		r := httptest.NewRequest(method, "http://"+testHost+path, strings.NewReader(body))
		for name, value := range headers {
			r.Header.Set(name, value)
		}
		return r
	}
	remember := map[string]string{rememberPasswordHeader: "1", autoSignInHeader: "0"}
	for _, c := range []struct {
		name    string
		r       *http.Request
		signing bool
		want    signInChoice
	}{
		{"password, remembered", request(http.MethodPost, "/api/auth/login", `{"login":" student01 ","password":"secret"}`, remember), true,
			signInChoice{Way: wayPassword, Account: "student01", Password: "secret", RememberPassword: true}},
		{"password, by default", request(http.MethodPost, "/api/auth/login", `{"login":"student01","password":"secret"}`, nil), true,
			signInChoice{Way: wayPassword, Account: "student01", Auto: true}},
		{"code", request(http.MethodPost, "/api/auth/sms/login", `{"phone":"13000000000","code":"123456"}`, remember), true,
			signInChoice{Way: waySMS, Account: "13000000000"}},
		{"scan", request(http.MethodPost, "/api/auth/wechat/poll", `{}`, map[string]string{autoSignInHeader: "1"}), true,
			signInChoice{Way: wayWechat, Auto: true}},
		{"sign-out", request(http.MethodPost, "/api/auth/logout", "", nil), false, signInChoice{}},
		{"not a sign-in", request(http.MethodGet, "/api/auth/login", "", nil), false, signInChoice{Way: wayPassword}},
	} {
		body, _ := io.ReadAll(c.r.Body)
		c.r.Body = io.NopCloser(bytes.NewReader(body))
		got, signing := signInChoiceOf(c.r)
		if signing != c.signing || got != c.want {
			t.Errorf("%s: choice = %+v, %v", c.name, got, signing)
		}
		// The service still reads the whole body.
		if rest, _ := io.ReadAll(c.r.Body); !bytes.Equal(rest, body) {
			t.Errorf("%s: the body became %q", c.name, rest)
		}
	}
}

func TestASignInTheStudentStartsComesAfterAResumeUnderWay(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	first, quit := openSignIn(t, dir, keys, server.URL)
	signIn(t, first)
	quit()

	app, quit := openSignIn(t, dir, keys, server.URL)
	hold, asked := make(chan struct{}), make(chan struct{}, 1)
	service.set(func(f *fakeEducoder) { f.hold, f.asked = hold, asked })
	resumed := make(chan string, 1)
	go func() { resumed <- app.resume(context.Background()) }()
	<-asked // the resume is asking Educoder
	signedIn := make(chan response, 1)
	go func() {
		signedIn <- call(t, app, http.MethodPost, "/api/auth/login", `{"login":"student01","password":"secret"}`, nil)
	}()
	time.Sleep(50 * time.Millisecond)
	if service.count() != 1 {
		t.Fatal("the sign-in went ahead of the resume under way")
	}
	close(hold)
	if got := <-resumed; got != resumeResumed {
		t.Fatalf("resume = %q", got)
	}
	if r := <-signedIn; r.Status != http.StatusOK {
		t.Fatalf("sign-in = %d %s", r.Status, r.Body)
	}
	// The student's own sign-in came last: the window uses it, and it is
	// the one kept.
	session, ok := app.server.Store().Get(app.window.cookie(web.SessionCookieName))
	if !ok || !strings.Contains(fmt.Sprint(session.Client.(*educoder.Client).SessionCookies()), "session-2") {
		t.Fatal("the window is not on the student's own sign-in")
	}
	if app.server.Store().Len() != 1 {
		t.Fatal("the resumed sign-in still has a session")
	}
	quit()
	service.set(func(f *fakeEducoder) { f.hold, f.valid = nil, map[string]string{"session-2": "student01"} })
	again, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, again); got != resumeResumed {
		t.Fatalf("resume of the student's sign-in = %q", got)
	}
}
