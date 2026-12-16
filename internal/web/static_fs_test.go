package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// A Vite build (the interface in ui/) is served as built: index.html with the
// version stamps, and the content-hashed files in assets/, which clients may
// keep. The manifest that marks the build, and anything else, stays private.
func TestStaticServesAViteBuild(t *testing.T) {
	files := fstest.MapFS{
		".vite/manifest.json":                 {Data: []byte(`{"index.html":{"file":"assets/index-AbC123de.js"}}`)},
		"index.html":                          {Data: []byte(`<!doctype html><html><head><script type="module" crossorigin src="/assets/index-AbC123de.js"></script><link rel="stylesheet" crossorigin href="/assets/index-Xy9_8765.css"></head><body><div id="root"></div></body></html>`)},
		"assets/index-AbC123de.js":            {Data: []byte(`console.log("app")`)},
		"assets/index-Xy9_8765.css":           {Data: []byte(`body{}`)},
		"assets/brand-logo-Q1w2E3r4.png":      {Data: []byte("\x89PNG\r\n\x1a\nlogo")},
		"assets/lxgwwenkai-subset-1-a1.woff2": {Data: []byte("wOF2")},
		"assets/icon-Zz.svg":                  {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"assets/index-AbC123de.js.map":        {Data: []byte("source maps must not leak")},
		"assets/.hidden.js":                   {Data: []byte("hidden must not leak")},
		"assets/link-Aa.js":                   {Data: []byte("symlink must not be served"), Mode: fs.ModeSymlink | 0o777},
		"recording.har":                       {Data: []byte("recording must not leak")},
		"styles.css":                          {Data: []byte("a stray file of the old layout is not served")},
		"dist/app.js":                         {Data: []byte("a stray file of the old layout is not served")},
	}
	handler := newStaticHandlerFS(files)
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		handler.ServeHTTP(rec, req)
		return rec
	}
	page := get(workbenchPath)
	body := page.Body.String()
	if page.Code != http.StatusOK || page.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(body, `name="app-version"`) || !strings.Contains(body, `src="/assets/index-AbC123de.js"`) {
		t.Fatalf("index: %d %q %s", page.Code, page.Header().Get("Cache-Control"), body)
	}
	revision, ok := handler.(interface{ assetRevision() string })
	if !ok || len(revision.assetRevision()) != 16 || !strings.Contains(body, revision.assetRevision()) {
		t.Fatalf("revision not stamped into index.html: %s", body)
	}
	for path, kind := range map[string]string{
		"/assets/index-AbC123de.js":            "text/javascript; charset=utf-8",
		"/assets/index-Xy9_8765.css":           "text/css; charset=utf-8",
		"/assets/brand-logo-Q1w2E3r4.png":      "image/png",
		"/assets/lxgwwenkai-subset-1-a1.woff2": "font/woff2",
		"/assets/icon-Zz.svg":                  "image/svg+xml",
	} {
		rec := get(path)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 || rec.Header().Get("Content-Type") != kind || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%s: status=%d type=%q cache=%q", path, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
	}
	if rec := get("/assets/index-AbC123de.js", "Accept-Encoding", "gzip"); rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("scripts should be sent compressed: %q", rec.Header().Get("Content-Encoding"))
	}
	if rec := get("/assets/lxgwwenkai-subset-1-a1.woff2", "Accept-Encoding", "gzip"); rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("woff2 is compressed already: %q", rec.Header().Get("Content-Encoding"))
	}
	for _, path := range []string{"/.vite/manifest.json", "/assets/index-AbC123de.js.map", "/assets/.hidden.js", "/assets/link-Aa.js", "/recording.har", "/styles.css", "/dist/app.js", "/assets/"} {
		if rec := get(path); rec.Code != http.StatusNotFound {
			t.Errorf("%s must stay private: status=%d", path, rec.Code)
		}
	}
}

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
	page := get(workbenchPath)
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
