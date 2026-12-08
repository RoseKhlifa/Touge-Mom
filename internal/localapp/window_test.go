package localapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWindowKeepsTheServiceCookies(t *testing.T) {
	var seen []string
	w := newWindow(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Cookie"))
		switch r.URL.Path {
		case "/login":
			http.SetCookie(rw, &http.Cookie{Name: "session", Value: "abc", Path: "/", MaxAge: 86400, HttpOnly: true})
			http.SetCookie(rw, &http.Cookie{Name: "attempt", Value: "q1", Path: "/api/auth/wechat", MaxAge: 300})
		case "/logout":
			http.SetCookie(rw, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
			rw.WriteHeader(http.StatusOK)
		case "/silent":
			// Sets a cookie and writes nothing: the headers still go out.
			http.SetCookie(rw, &http.Cookie{Name: "attempt", Value: "", MaxAge: -1})
			return
		}
		_, _ = rw.Write([]byte("ok"))
	}))
	send := func(path, cookie string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://"+testHost+path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		rec := httptest.NewRecorder()
		w.ServeHTTP(rec, req)
		if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
			t.Fatalf("%s: the webview received cookies %q", path, got)
		}
		return rec
	}

	send("/login", "")
	// The webview's own cookies never reach the service.
	send("/page", "session=forged")
	if got := seen[1]; !strings.Contains(got, "session=abc") || !strings.Contains(got, "attempt=q1") || strings.Contains(got, "forged") {
		t.Fatalf("cookies sent after sign-in: %q", got)
	}
	send("/logout", "")
	send("/silent", "")
	send("/page", "")
	if got := seen[len(seen)-1]; got != "" {
		t.Fatalf("cookies sent after sign-out: %q", got)
	}
}

func TestWindowOriginIsTheRequestHost(t *testing.T) {
	for _, tc := range []struct {
		origin, host string
		ok           bool
	}{
		{"http://wails.localhost", "wails.localhost", true},
		{"wails://localhost", "localhost", true},
		{"https://wails.localhost", "wails.localhost", true},
		{"https://evil.example", "wails.localhost", false},
		{"http://localhost", "wails.localhost", false},
		{"http://user@wails.localhost", "wails.localhost", false},
		{"null", "wails.localhost", false},
		{"wails.localhost", "wails.localhost", false},
	} {
		if got := sameHost(tc.origin, tc.host); got != tc.ok {
			t.Errorf("sameHost(%q, %q) = %v", tc.origin, tc.host, got)
		}
	}
}
