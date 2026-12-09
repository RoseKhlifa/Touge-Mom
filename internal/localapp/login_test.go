package localapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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

// fakeEducoder signs in one student and accepts the sessions it lists.
type fakeEducoder struct {
	mu     sync.Mutex
	logins int
	valid  map[string]bool
	down   bool
	// hold, when set, keeps user-info requests waiting until it is closed;
	// asked hears of the first one.
	hold  chan struct{}
	asked chan struct{}
}

func newFakeEducoder() *fakeEducoder { return &fakeEducoder{valid: map[string]bool{}} }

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
		f.logins++
		session := fmt.Sprintf("session-%d", f.logins)
		f.valid[session] = true
		http.SetCookie(w, &http.Cookie{Name: "_educoder_session", Value: session, Path: "/"})
		_, _ = io.WriteString(w, `{"user_id":4567890,"login":"student01","name":"学生甲"}`)
	case r.URL.Path == "/api/users/get_user_info.json":
		if cookie, err := r.Cookie("_educoder_session"); err == nil && f.valid[cookie.Value] {
			_, _ = io.WriteString(w, `{"user_id":4567890,"login":"student01","real_name":"学生甲","identity":"student"}`)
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

func signIn(t *testing.T, app *App) {
	t.Helper()
	if r := call(t, app, http.MethodPost, "/api/auth/login", `{"login":"student01","password":"secret"}`, nil); r.Status != http.StatusOK {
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

func remembered(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, loginFile))
	return err == nil
}

func TestTheSignInIsKeptSealedResumedAndForgottenOnSigningOut(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()

	first, quit := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, first); got != resumeNone {
		t.Fatalf("resume before any sign-in = %q", got)
	}
	signIn(t, first)
	sealed, err := os.ReadFile(filepath.Join(dir, loginFile))
	if err != nil || !keys.has(loginKeySecret) {
		t.Fatalf("the sign-in was not kept: %v", err)
	}
	for _, clear := range []string{"session-1", "student01", "_educoder_session"} {
		if bytes.Contains(sealed, []byte(clear)) {
			t.Fatalf("the kept sign-in shows %q", clear)
		}
	}
	if got := resumeStatus(t, first); got != resumeSignedIn {
		t.Fatalf("resume while signed in = %q", got)
	}
	// Educoder renews the session while the client runs; quitting keeps the
	// renewed one.
	base, _ := url.Parse(server.URL)
	first.login.mu.Lock()
	first.login.client.HTTP.Jar.SetCookies(base, []*http.Cookie{{Name: "_educoder_session", Value: "renewed", Path: "/"}})
	first.login.mu.Unlock()
	service.set(func(f *fakeEducoder) { f.valid = map[string]bool{"renewed": true} })
	quit()

	second, quit := openSignIn(t, dir, keys, server.URL)
	if signedInAs(t, second) != "" {
		t.Fatal("signed in before the sign-in was resumed")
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
	if r := call(t, second, http.MethodPost, "/api/auth/logout", "", nil); r.Status != http.StatusOK {
		t.Fatalf("sign-out = %d %s", r.Status, r.Body)
	}
	if remembered(dir) || keys.has(loginKeySecret) {
		t.Fatal("signing out left the sign-in behind")
	}
	quit()

	third, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, third); got != resumeNone || signedInAs(t, third) != "" {
		t.Fatalf("resume after signing out = %q", got)
	}
}

func TestASignInEducoderTurnsDownIsForgottenAndOneItCannotCheckKept(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	first, quit := openSignIn(t, dir, keys, server.URL)
	signIn(t, first)
	quit()

	service.set(func(f *fakeEducoder) { f.down = true })
	second, quit := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, second); got != resumeUnreachable || !remembered(dir) {
		t.Fatalf("resume with Educoder down = %q, kept %v", got, remembered(dir))
	}
	// Trying again once Educoder answers works without a restart.
	service.set(func(f *fakeEducoder) { f.down = false })
	if got := resumeStatus(t, second); got != resumeResumed || signedInAs(t, second) != "学生甲" {
		t.Fatalf("second try = %q", got)
	}
	quit()

	service.set(func(f *fakeEducoder) { f.valid = map[string]bool{} })
	third, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, third); got != resumeExpired || remembered(dir) || keys.has(loginKeySecret) {
		t.Fatalf("resume of an ended sign-in = %q, kept %v", got, remembered(dir))
	}
	if got := resumeStatus(t, third); got != resumeNone {
		t.Fatalf("an ended sign-in came back: %q", got)
	}
}

func TestASealedSignInIsUselessWithoutItsKey(t *testing.T) {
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
	if got := resumeStatus(t, second); got != resumeNone || remembered(dir) {
		t.Fatalf("resume with another key = %q, kept %v", got, remembered(dir))
	}
}

func TestRememberingCanBeTurnedOffAndNeedsAKeychain(t *testing.T) {
	service := newFakeEducoder()
	server := httptest.NewServer(service)
	defer server.Close()
	dir, keys := t.TempDir(), newTestKeychain()
	app, quit := openSignIn(t, dir, keys, server.URL)
	if !settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil)).RememberLogin {
		t.Fatal("remembering is not on by default")
	}
	signIn(t, app)
	off := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"remember_login":false}`, nil))
	if off.RememberLogin || remembered(dir) || keys.has(loginKeySecret) {
		t.Fatal("turning it off kept the sign-in")
	}
	if signedInAs(t, app) != "学生甲" {
		t.Fatal("turning it off signed the student out")
	}
	signIn(t, app)
	if remembered(dir) {
		t.Fatal("kept a sign-in with remembering off")
	}
	on := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"remember_login":true}`, nil))
	if !on.RememberLogin || !remembered(dir) {
		t.Fatal("turning it on did not keep the current sign-in")
	}
	quit()
	again, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, again); got != resumeResumed {
		t.Fatalf("resume = %q", got)
	}

	// Without a keychain nothing is kept, whatever the setting says.
	bare := t.TempDir()
	lone, _ := openSignIn(t, bare, NewMemorySecrets(), server.URL)
	if settingsOf(t, call(t, lone, http.MethodGet, "/api/local/settings", "", nil)).RememberLogin {
		t.Fatal("remembering shown as on without a keychain")
	}
	signIn(t, lone)
	if remembered(bare) {
		t.Fatal("kept a sign-in without a keychain")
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
	quit()
	service.set(func(f *fakeEducoder) { f.hold, f.valid = nil, map[string]bool{"session-2": true} })
	again, _ := openSignIn(t, dir, keys, server.URL)
	if got := resumeStatus(t, again); got != resumeResumed {
		t.Fatalf("resume of the student's sign-in = %q", got)
	}
}
