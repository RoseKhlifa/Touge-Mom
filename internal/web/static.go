package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	buildinfo "educoder-cli"
)

type staticAsset struct {
	body, gzip []byte
	kind, etag string
	modified   time.Time
	// immutable marks a file whose URL changes whenever its content does, so
	// clients may keep it for a year.
	immutable bool
}

type staticHandler map[string]staticAsset

// staticFiles is where the interface comes from: the web directory on disk,
// or the copy embedded in the packaged desktop client.
type staticFiles interface {
	// read returns a regular file; a symbolic link is refused.
	read(name string) (body []byte, modified time.Time, ok bool)
	// walk reports each regular file below dir by its slash-separated name,
	// without following symbolic links.
	walk(dir string, found func(name string))
}

type diskFiles string

func (root diskFiles) read(name string) ([]byte, time.Time, bool) {
	filename := filepath.Join(string(root), filepath.FromSlash(name))
	info, err := os.Lstat(filename)
	if err != nil || !info.Mode().IsRegular() {
		return nil, time.Time{}, false
	}
	body, err := os.ReadFile(filename)
	if err != nil {
		return nil, time.Time{}, false
	}
	return body, info.ModTime(), true
}

// WalkDir never follows symlinks, including a symlinked dist itself. This
// prevents accidentally packaging or serving files outside the public build
// tree.
func (root diskFiles) walk(dir string, found func(string)) {
	_ = filepath.WalkDir(filepath.Join(string(root), filepath.FromSlash(dir)), func(filename string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if relative, err := filepath.Rel(string(root), filename); err == nil {
			found(filepath.ToSlash(relative))
		}
		return nil
	})
}

type fsFiles struct{ fsys fs.FS }

func (files fsFiles) read(name string) ([]byte, time.Time, bool) {
	info, err := fs.Lstat(files.fsys, name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, time.Time{}, false
	}
	body, err := fs.ReadFile(files.fsys, name)
	if err != nil {
		return nil, time.Time{}, false
	}
	return body, info.ModTime(), true
}

func (files fsFiles) walk(dir string, found func(string)) {
	_ = fs.WalkDir(files.fsys, dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		found(name)
		return nil
	})
}

// Cache only public build outputs at startup. Source files, build helpers,
// symlinks, directory listings and arbitrary SPA paths are never exposed.
func newStaticHandler(dir string) http.Handler { return newStaticFiles(diskFiles(dir)) }

// newStaticHandlerFS serves the interface from fsys, laid out like the web
// directory: the packaged desktop client embeds it.
func newStaticHandlerFS(fsys fs.FS) http.Handler { return newStaticFiles(fsFiles{fsys}) }

// viteManifest marks the output of a Vite build (the interface in ui/).
const viteManifest = ".vite/manifest.json"

func newStaticFiles(files staticFiles) http.Handler {
	if _, _, ok := files.read(viteManifest); ok {
		return newViteFiles(files)
	}
	assets := staticHandler{}
	load := func(name, kind string) {
		body, modified, ok := files.read(name)
		if ok {
			assets["/"+name] = staticAsset{body: body, kind: kind, modified: modified}
		}
	}
	load("index.html", "text/html; charset=utf-8")
	load("styles.css", "text/css; charset=utf-8")
	// Brand artwork is an explicit public asset, not a general assets directory.
	// Unrelated files (including accidental recordings or credentials) stay private.
	load("assets/brand-logo.png", "image/png")
	files.walk("dist", func(name string) {
		if publicJS(name) {
			load(name, "text/javascript; charset=utf-8")
		}
	})
	// Vendored webfont package: the @font-face stylesheets plus the subset
	// slices they point at. Same walk discipline as dist, so directories,
	// symlinks and anything that is not a stylesheet or a slice stay private.
	// Font bytes are deliberately absent from the revision graph below: the
	// package is pinned per release, and hashing ~9 MB at every boot would buy
	// no cache correctness.
	files.walk("fonts", func(name string) {
		if publicFont(name) {
			load(name, fontContentType(name))
		}
	})
	// Version the complete module graph, not only index.html's entry point.
	// A dependency change must change its URL even when an intermediary cache
	// retains an older unversioned jobs.js/api.js. One hash for the original
	// graph also handles cycles without recursively hashing rewritten imports.
	moduleNames := make([]string, 0, len(assets))
	for name := range assets {
		if publicJS(strings.TrimPrefix(name, "/")) {
			moduleNames = append(moduleNames, name)
		}
	}
	sort.Strings(moduleNames)
	graph := sha256.New()
	for _, name := range moduleNames {
		_, _ = fmt.Fprintf(graph, "%d:%s:%d:", len(name), name, len(assets[name].body))
		_, _ = graph.Write(assets[name].body)
	}
	for _, name := range []string{"/index.html", "/styles.css"} {
		if asset, ok := assets[name]; ok {
			_, _ = fmt.Fprintf(graph, "%d:%s:%d:", len(name), name, len(asset.body))
			_, _ = graph.Write(asset.body)
		}
	}
	revision := fmt.Sprintf("%x", graph.Sum(nil))[:16]
	if entry, ok := assets["/index.html"]; ok {
		entry.body = versionEntryHTML(entry.body, revision)
		entry.modified = time.Time{}
		assets["/index.html"] = entry
	}
	for name, asset := range assets {
		if publicJS(strings.TrimPrefix(name, "/")) {
			asset.body = versionModuleImports(name, asset.body, assets, revision)
			// The representation also depends on other files. Its own mtime
			// cannot validate it after a dependency-only update; use the strong
			// representation ETag instead of If-Modified-Since.
			asset.modified = time.Time{}
		}
		// The webfont package is vendored per release and its subset slices
		// never change in place, so clients may keep them for a year instead
		// of revalidating ~200 files. An upgrade must therefore be published
		// under a new /fonts/<package>/ directory, since these URLs carry no
		// revision.
		asset.immutable = strings.HasPrefix(name, "/fonts/")
		assets[name] = asset
	}
	return assets.finish()
}

// finish adds each file's gzip copy and strong ETag.
func (s staticHandler) finish() staticHandler {
	for name, asset := range s {
		// woff2 payloads are already Brotli-compressed internally. A gzip copy
		// of the whole font subset set would cost another ~9 MB of resident
		// memory plus the boot CPU to produce it, for no transfer win, so these
		// assets keep only their identity body; ServeHTTP treats a missing
		// gzip copy as "serve identity".
		if asset.kind != "font/woff2" {
			var compressed bytes.Buffer
			zw := gzip.NewWriter(&compressed)
			_, _ = zw.Write(asset.body)
			_ = zw.Close()
			asset.gzip = compressed.Bytes()
		}
		asset.etag = fmt.Sprintf("%x", sha256.Sum256(asset.body))
		s[name] = asset
	}
	return s
}

// newViteFiles serves a Vite build: index.html, and the files the build
// wrote to assets/, whose names carry a hash of their content. Anything
// else in the build directory, the manifest included, stays private.
func newViteFiles(files staticFiles) http.Handler {
	assets := staticHandler{}
	body, _, ok := files.read("index.html")
	if !ok {
		return assets
	}
	files.walk("assets", func(name string) {
		kind := viteAssetType(name)
		if kind == "" {
			return
		}
		if body, modified, ok := files.read(name); ok {
			assets["/"+name] = staticAsset{body: body, kind: kind, modified: modified, immutable: true}
		}
	})
	// index.html names every script and stylesheet by its hash, so its own
	// hash changes with any of them.
	revision := fmt.Sprintf("%x", sha256.Sum256(body))[:16]
	assets["/index.html"] = staticAsset{body: versionEntryHTML(body, revision), kind: "text/html; charset=utf-8"}
	return assets.finish()
}

// viteAssetType is the content type of a file Vite wrote to assets/, or ""
// for anything that is not a public build output.
func viteAssetType(name string) string {
	if !strings.HasPrefix(name, "assets/") || strings.ContainsAny(name, `\:`) {
		return ""
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return ""
		}
	}
	switch path.Ext(name) {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	case ".png":
		return "image/png"
	case ".svg":
		return "image/svg+xml"
	}
	return ""
}

var publicEntryAsset = regexp.MustCompile(`(?:src|href)=["']([^"']+)["']`)
var publicAssetRevision = regexp.MustCompile(`name="app-asset-revision" content="([a-f0-9]{16})"`)

func versionEntryHTML(body []byte, revision string) []byte {
	meta := []byte(`<meta name="app-asset-revision" content="` + revision + `"><meta name="app-version" content="` + html.EscapeString(buildinfo.Current()) + `">`)
	if bytes.Contains(body, []byte("</head>")) {
		body = bytes.Replace(body, []byte("</head>"), append(meta, []byte("</head>")...), 1)
	} else {
		body = append(meta, body...)
	}
	return publicEntryAsset.ReplaceAllFunc(body, func(attribute []byte) []byte {
		match := publicEntryAsset.FindSubmatch(attribute)
		if len(match) != 2 {
			return attribute
		}
		parsed, err := url.Parse(string(match[1]))
		if err != nil || parsed.IsAbs() || parsed.Host != "" {
			return attribute
		}
		name := strings.TrimPrefix(strings.TrimPrefix(parsed.Path, "./"), "/")
		if name != "dist/app.js" && name != "styles.css" {
			return attribute
		}
		q := parsed.Query()
		q.Set("__asset", revision)
		parsed.RawQuery = q.Encode()
		return bytes.Replace(attribute, match[1], []byte(parsed.String()), 1)
	})
}

func (s staticHandler) assetRevision() string {
	asset, ok := s["/index.html"]
	if !ok {
		return ""
	}
	match := publicAssetRevision.FindSubmatch(asset.body)
	if len(match) == 2 {
		return string(match[1])
	}
	return ""
}

// moduleToken records source offsets so rewriting changes only literal module
// specifiers, never surrounding formatting, comments, or ordinary strings.
type moduleToken struct {
	text       string
	start, end int
	quoted     bool
}

func moduleTokens(body []byte) []moduleToken {
	var tokens []moduleToken
	for i := 0; i < len(body); {
		start := i
		switch body[i] {
		case ' ', '\t', '\r', '\n':
			i++
			continue
		case '/':
			if i+1 < len(body) && body[i+1] == '/' {
				for i < len(body) && body[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < len(body) && body[i+1] == '*' {
				i += 2
				for i+1 < len(body) && !(body[i] == '*' && body[i+1] == '/') {
					i++
				}
				i = min(i+2, len(body))
				continue
			}
			// Skip regex literals in expression-start positions. In particular,
			// /import('./x.js')/ must not become an actual module dependency.
			previous := ""
			if len(tokens) > 0 {
				previous = tokens[len(tokens)-1].text
			}
			if previous == "" || strings.Contains("=([{,:;!?", previous) || previous == "return" || previous == "throw" || previous == "case" || previous == ">" {
				i++
				inClass := false
				for i < len(body) && body[i] != '\n' && body[i] != '\r' {
					if body[i] == '\\' {
						i = min(i+2, len(body))
						continue
					}
					if body[i] == '[' {
						inClass = true
					} else if body[i] == ']' {
						inClass = false
					} else if body[i] == '/' && !inClass {
						i++
						break
					}
					i++
				}
				tokens = append(tokens, moduleToken{text: "/regex/", start: start, end: i})
				continue
			}
		case '\'', '"', '`':
			quote := body[i]
			i++
			for i < len(body) {
				if body[i] == '\\' {
					i = min(i+2, len(body))
					continue
				}
				if body[i] == quote {
					i++
					break
				}
				i++
			}
			tokens = append(tokens, moduleToken{text: string(body[start:i]), start: start, end: i, quoted: quote != '`'})
			continue
		}
		if body[i] == '_' || body[i] == '$' || body[i] >= 'a' && body[i] <= 'z' || body[i] >= 'A' && body[i] <= 'Z' || body[i] >= '0' && body[i] <= '9' {
			for i < len(body) && (body[i] == '_' || body[i] == '$' || body[i] >= 'a' && body[i] <= 'z' || body[i] >= 'A' && body[i] <= 'Z' || body[i] >= '0' && body[i] <= '9') {
				i++
			}
		} else {
			i++
		}
		tokens = append(tokens, moduleToken{text: string(body[start:i]), start: start, end: i})
	}
	return tokens
}

func versionModuleImports(name string, body []byte, assets staticHandler, revision string) []byte {
	tokens := moduleTokens(body)
	specifiers := make(map[int]bool)
	for i, token := range tokens {
		if (token.text != "import" && token.text != "export") || i+1 >= len(tokens) || i > 0 && tokens[i-1].text == "." {
			continue
		}
		next := i + 1
		if token.text == "import" && tokens[next].quoted {
			specifiers[next] = true // side-effect import
			continue
		}
		if token.text == "import" && tokens[next].text == "(" {
			if next+2 < len(tokens) && tokens[next+1].quoted && (tokens[next+2].text == ")" || tokens[next+2].text == ",") {
				specifiers[next+1] = true // literal dynamic import
			}
			continue
		}
		if token.text == "export" && tokens[next].text != "{" && tokens[next].text != "*" {
			continue
		}
		depth := 0
		for j := next; j+1 < len(tokens); j++ {
			switch tokens[j].text {
			case "{":
				depth++
			case "}":
				depth--
			}
			if depth == 0 && tokens[j].text == "from" && tokens[j+1].quoted {
				specifiers[j+1] = true
				break
			}
			if depth < 0 || depth == 0 && (tokens[j].text == ";" || tokens[j].text == "(" || tokens[j].text == "." || tokens[j].quoted) {
				break
			}
		}
	}
	var rewritten bytes.Buffer
	last := 0
	for i, token := range tokens {
		if !specifiers[i] || len(token.text) < 2 || token.text[len(token.text)-1] != token.text[0] {
			continue
		}
		specifier := token.text[1 : len(token.text)-1]
		if strings.ContainsRune(specifier, '\\') || !(strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../") || strings.HasPrefix(specifier, "/")) {
			continue
		}
		locator, err := url.Parse(specifier)
		if err != nil || locator.Scheme != "" || locator.Host != "" || locator.User != nil || !strings.HasSuffix(locator.Path, ".js") {
			continue
		}
		resolved := locator.Path
		if !strings.HasPrefix(resolved, "/") {
			resolved = path.Join(path.Dir(name), resolved)
		}
		if _, ok := assets[path.Clean(resolved)]; !ok || !publicJS(strings.TrimPrefix(path.Clean(resolved), "/")) {
			continue
		}
		// Keep existing parameters and fragments byte-for-byte. The reserved
		// cache key is appended without changing application query semantics.
		fragment := ""
		if index := strings.IndexByte(specifier, '#'); index >= 0 {
			fragment, specifier = specifier[index:], specifier[:index]
		}
		separator := "?"
		if strings.Contains(specifier, "?") {
			separator = "&"
		}
		rewritten.Write(body[last : token.start+1])
		rewritten.WriteString(specifier + separator + "__asset=" + revision + fragment)
		last = token.end - 1
	}
	if last == 0 {
		return body
	}
	rewritten.Write(body[last:])
	return rewritten.Bytes()
}

func publicJS(name string) bool {
	if !strings.HasPrefix(name, "dist/") || !strings.HasSuffix(name, ".js") || strings.ContainsAny(name, `\:`) {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

// Only the vendored webfont package is public under fonts/: its @font-face
// stylesheets and woff2 slices. Licence texts, hidden files and any other
// extension stay private, exactly as publicJS restricts the build tree.
func publicFont(name string) bool {
	if !strings.HasPrefix(name, "fonts/") || strings.ContainsAny(name, `\:`) || fontContentType(name) == "" {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

func fontContentType(name string) string {
	if !strings.HasPrefix(name, "fonts/") {
		return ""
	}
	switch path.Ext(name) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	}
	return ""
}

func (s staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	name := r.URL.Path
	if strings.ContainsAny(name, `\:`) || path.Clean(name) != name || strings.ContainsRune(name, 0) {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "/users/") || strings.HasPrefix(name, "/classrooms/") {
		// Old original-site bookmarks land on the workbench; its UI owns the
		// selected classroom and task in memory instead of path-based routes.
		http.Redirect(w, r, workbenchPath, http.StatusTemporaryRedirect)
		return
	}
	switch name {
	case workbenchPath:
		name = "/index.html"
	case "/index.html":
		// The page has one address: where it is not "/", index.html is sent
		// there.
		if workbenchPath != "/" {
			http.Redirect(w, r, workbenchPath, http.StatusMovedPermanently)
			return
		}
	}
	asset, ok := s[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", asset.kind)
	// Revalidate on every navigation while allowing a 304 for unchanged files
	// after a release or browser refresh; only files whose URL changes with
	// their content are kept without asking.
	cache := "no-cache"
	if asset.immutable {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Add("Vary", "Accept-Encoding")
	body, variant := asset.body, "identity"
	// A missing gzip copy means the payload is already compressed (woff2).
	if len(asset.gzip) > 0 && r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		body, variant = asset.gzip, "gzip"
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("ETag", `"`+asset.etag+"-"+variant+`"`)
	http.ServeContent(w, r, name, asset.modified, bytes.NewReader(body))
}

func acceptsGzip(value string) bool {
	for _, option := range strings.Split(value, ",") {
		parts := strings.Split(option, ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		quality := 1.0
		for _, parameter := range parts[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if ok && strings.EqualFold(key, "q") {
				parsed, err := strconv.ParseFloat(value, 64)
				if err != nil || parsed < 0 || parsed > 1 {
					return false
				}
				quality = parsed
			}
		}
		return quality > 0
	}
	return false
}
