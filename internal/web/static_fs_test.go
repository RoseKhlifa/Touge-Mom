package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// The packaged desktop client serves the interface embedded in its
// executable with the same public-file rules as the web directory on disk.
func TestStaticServesAnEmbeddedInterface(t *testing.T) {
	files := fstest.MapFS{
		"index.html":                       {Data: []byte(`<!doctype html><head><link rel="stylesheet" href="styles.css"></head><script type="module" src="./dist/app.js"></script>`)},
		"styles.css":                       {Data: []byte("body{}")},
		"assets/brand-logo.png":            {Data: []byte("\x89PNG\r\n\x1a\nlogo")},
		"assets/private.png":               {Data: []byte("unrelated image must not leak")},
		"dist/app.js":                      {Data: []byte(`import { api } from './api.js'; api();`)},
		"dist/api.js":                      {Data: []byte(`export function api() {}`)},
		"dist/app.d.ts":                    {Data: []byte("declarations must not leak")},
		"dist/.hidden/x.js":                {Data: []byte("hidden must not leak")},
		"fonts/pkg/regular.css":            {Data: []byte("@font-face{}")},
		"fonts/pkg/files/slice.woff2":      {Data: []byte("wOF2")},
		"fonts/pkg/OFL.txt":                {Data: []byte("license text is not a webfont")},
		"recording.har":                    {Data: []byte("recording must not leak")},
		"src/app.ts":                       {Data: []byte("source must not leak")},
		"dist/link.js":                     {Data: []byte("symlink must not be served"), Mode: fs.ModeSymlink | 0o777},
		"fonts/pkg/files/unknown-type.bin": {Data: []byte("not a font")},
	}
	handler := newStaticHandlerFS(files)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	page := get("/")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `./dist/app.js?__asset=`) || !strings.Contains(page.Body.String(), `name="app-version"`) {
		t.Fatalf("index: %d %s", page.Code, page.Body.String())
	}
	app := get("/dist/app.js")
	if app.Code != http.StatusOK || !strings.Contains(app.Body.String(), "./api.js?__asset=") || app.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("app.js: %d %q %s", app.Code, app.Header().Get("Content-Type"), app.Body.String())
	}
	for _, path := range []string{"/styles.css", "/assets/brand-logo.png", "/dist/api.js", "/fonts/pkg/regular.css", "/fonts/pkg/files/slice.woff2"} {
		if rec := get(path); rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("%s: status=%d", path, rec.Code)
		}
	}
	for _, path := range []string{"/assets/private.png", "/dist/app.d.ts", "/dist/.hidden/x.js", "/fonts/pkg/OFL.txt", "/recording.har", "/src/app.ts", "/dist/link.js", "/fonts/pkg/files/unknown-type.bin", "/dist/"} {
		if rec := get(path); rec.Code != http.StatusNotFound {
			t.Errorf("%s must stay private: status=%d", path, rec.Code)
		}
	}
}
