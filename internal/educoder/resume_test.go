package educoder

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAccounts is the service's view of sign-ins: a session cookie value
// names the account it signs in.
type fakeAccounts struct {
	mu       sync.Mutex
	sessions map[string]string // _educoder_session -> user JSON
	answer   func(w http.ResponseWriter) bool
	seen     []string // Pc-Authorization of each user-info request
}

func (f *fakeAccounts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/api/accounts/login.json":
		http.SetCookie(w, &http.Cookie{Name: "_educoder_session", Value: "session-one", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "autologin_trustie", Value: "remember-one", Path: "/"})
		_, _ = io.WriteString(w, `{"user_id":4567890,"login":"student01","name":"学生甲"}`)
	case "/api/users/get_user_info.json":
		f.seen = append(f.seen, r.Header.Get("Pc-Authorization"))
		if f.answer != nil && f.answer(w) {
			return
		}
		cookie, err := r.Cookie("_educoder_session")
		if err != nil || f.sessions[cookie.Value] == "" {
			_, _ = io.WriteString(w, `{"status":401,"message":"请登录"}`)
			return
		}
		if remember, err := r.Cookie("autologin_trustie"); err != nil || remember.Value != "remember-one" {
			_, _ = io.WriteString(w, `{"status":401,"message":"请登录"}`)
			return
		}
		_, _ = io.WriteString(w, f.sessions[cookie.Value])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestASignInIsSavedAndResumedOnlyWhileTheServiceAcceptsIt(t *testing.T) {
	ctx := context.Background()
	service := &fakeAccounts{sessions: map[string]string{"session-one": `{"user_id":4567890,"login":"student01","real_name":"学生甲"}`}}
	server := httptest.NewServer(service)
	defer server.Close()

	first := New(server.URL)
	if first.SessionCookies() != nil {
		t.Fatal("a client that never signed in has cookies to save")
	}
	user, err := first.Login(ctx, "student01", "secret")
	if err != nil {
		t.Fatal(err)
	}
	saved := first.SessionCookies()
	if len(saved) != 2 {
		t.Fatalf("saved %+v, want the session and the remember-me cookie", saved)
	}

	second, again, err := Resume(ctx, server.URL, saved, *user)
	if err != nil || again.UserID != 4567890 || again.RealName != "学生甲" || second.LoginName != "student01" {
		t.Fatalf("resume: %+v %v", again, err)
	}
	if service.seen[len(service.seen)-1] != "session-one" {
		t.Fatalf("the check did not carry the session: %q", service.seen)
	}
	// A cookie that is not one leaves the rest of the sign-in working.
	if _, _, err := Resume(ctx, server.URL, append([]SavedCookie{{Name: "bad name", Value: "x"}}, saved...), *user); err != nil {
		t.Fatalf("with an odd cookie: %v", err)
	}
	// The ID decides; a login is compared only when the ID is unknown.
	if _, _, err := Resume(ctx, server.URL, saved, User{Login: "STUDENT01"}); err != nil {
		t.Fatalf("by login: %v", err)
	}
	for name, account := range map[string]User{"another ID": {UserID: 7, Login: "student01"}, "another login": {Login: "student02"}, "nobody": {}} {
		if _, _, err := Resume(ctx, server.URL, saved, account); !errors.Is(err, ErrSessionExpired) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// Signed out on the service: every way of saying so counts.
	for name, answer := range map[string]func(http.ResponseWriter) bool{
		"status":    func(w http.ResponseWriter) bool { _, _ = io.WriteString(w, `{"status":-1}`); return true },
		"anonymous": func(w http.ResponseWriter) bool { _, _ = io.WriteString(w, `{"login":"","user_id":0}`); return true },
		"401":       func(w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true },
	} {
		service.mu.Lock()
		service.answer = answer
		service.mu.Unlock()
		if _, _, err := Resume(ctx, server.URL, saved, *user); !errors.Is(err, ErrSessionExpired) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// A busy or unreachable service proves nothing either way.
	service.mu.Lock()
	service.answer = func(w http.ResponseWriter) bool { w.WriteHeader(http.StatusBadGateway); return true }
	service.mu.Unlock()
	if _, _, err := Resume(ctx, server.URL, saved, *user); err == nil || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("busy: %v", err)
	}
	service.mu.Lock()
	service.answer = func(http.ResponseWriter) bool { time.Sleep(200 * time.Millisecond); return false }
	service.mu.Unlock()
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, _, err := Resume(short, server.URL, saved, *user); err == nil || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("too slow: %v", err)
	}
	service.mu.Lock()
	service.answer = nil
	delete(service.sessions, "session-one")
	service.mu.Unlock()
	if _, _, err := Resume(ctx, server.URL, saved, *user); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("ended session: %v", err)
	}

	// Saved data that cannot be a sign-in is refused without asking.
	asked := len(service.seen)
	for name, cookies := range map[string][]SavedCookie{
		"none":       nil,
		"no session": {{Name: "autologin_trustie", Value: "remember-one"}},
		"only odd":   {{Name: "_educoder_session", Value: "a;b"}},
		"too much":   {{Name: "_educoder_session", Value: strings.Repeat("a", maxSavedCookieBytes)}},
	} {
		if _, _, err := Resume(ctx, server.URL, cookies, *user); !errors.Is(err, ErrSessionExpired) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(service.seen) != asked {
		t.Fatal("asked the service about cookies that cannot sign in")
	}
}
