package localapp

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// window carries requests between the client's window and the service. The
// window reaches the App in process: Wails hands it each request of the
// system webview, never one from the network. So it plays the parts a
// browser plays for a website:
//
//   - Same origin. A request naming another origin, or a cross-site fetch, is
//     refused. The page's own origin is the request's host under the scheme
//     Wails gives the window (http://wails.localhost on Windows,
//     wails://localhost on macOS); the service accepts only http and https
//     origins, so a checked origin is removed before the service sees it.
//   - Cookies. WKWebView drops cookies that a wails:// response sets, so the
//     window keeps the cookies the service sets (the session after sign-in,
//     a WeChat sign-in attempt) and sends them with every request. The page
//     never sees them. One window, one student: a cookie is known by name.
type window struct {
	next http.Handler

	mu      sync.Mutex
	cookies map[string]string
}

func newWindow(next http.Handler) *window {
	return &window{next: next, cookies: map[string]string{}}
}

func (w *window) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && !sameHost(origin, r.Host) {
		writeError(rw, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "请求来源不匹配")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(rw, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "请求来源不匹配")
		return
	}
	r = r.Clone(r.Context())
	r.Header.Del("Origin")
	r.Header.Del("Cookie")
	w.mu.Lock()
	for name, value := range w.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w.mu.Unlock()
	keeper := &cookieKeeper{ResponseWriter: rw, window: w}
	// A handler that writes nothing still has its headers sent afterwards.
	defer keeper.keep()
	w.next.ServeHTTP(keeper, r)
}

// cookie returns the value of the window's cookie name, or "".
func (w *window) cookie(name string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cookies[name]
}

// setCookie stores a cookie the service handed over outside a response: the
// session of a resumed sign-in.
func (w *window) setCookie(name, value string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cookies[name] = value
}

// dropCookie forgets a cookie, as when the window leaves its sign-in.
func (w *window) dropCookie(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.cookies, name)
}

// sameHost reports whether origin is a page on host, under any scheme.
func sameHost(origin, host string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && parsed.User == nil && strings.EqualFold(parsed.Host, host)
}

// keepCookies stores the cookies of Set-Cookie header lines; an expired or
// emptied cookie is removed, as a browser would.
func (w *window) keepCookies(lines []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, line := range lines {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			continue
		}
		if cookie.Value == "" || cookie.MaxAge < 0 || (!cookie.Expires.IsZero() && !cookie.Expires.After(time.Now())) {
			delete(w.cookies, cookie.Name)
			continue
		}
		w.cookies[cookie.Name] = cookie.Value
	}
}

// cookieKeeper takes the cookies out of a response before its headers go to
// the webview.
type cookieKeeper struct {
	http.ResponseWriter
	window *window
	kept   bool
}

func (k *cookieKeeper) keep() {
	if k.kept {
		return
	}
	k.kept = true
	header := k.ResponseWriter.Header()
	if lines := header.Values("Set-Cookie"); len(lines) > 0 {
		k.window.keepCookies(lines)
		header.Del("Set-Cookie")
	}
}

func (k *cookieKeeper) WriteHeader(status int) {
	k.keep()
	k.ResponseWriter.WriteHeader(status)
}

func (k *cookieKeeper) Write(p []byte) (int, error) {
	k.keep()
	return k.ResponseWriter.Write(p)
}

func (k *cookieKeeper) Flush() {
	k.keep()
	if flusher, ok := k.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (k *cookieKeeper) Unwrap() http.ResponseWriter { return k.ResponseWriter }
