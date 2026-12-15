package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// smallRanges makes downloads come in ranges of a thousand bytes, four at a
// time, and makes their pauses short.
func smallRanges(t *testing.T) {
	t.Helper()
	oldChunk, oldParallel, oldWait, oldWaitMax, oldEvery, oldStall := chunkSize, parallel, retryWait, retryWaitMax, progressEvery, stallTimeout
	chunkSize, parallel, retryWait, retryWaitMax, progressEvery, stallTimeout = 1000, 4, time.Millisecond, 5*time.Millisecond, time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() {
		chunkSize, parallel, retryWait, retryWaitMax, progressEvery, stallTimeout = oldChunk, oldParallel, oldWait, oldWaitMax, oldEvery, oldStall
	})
}

// mirror serves program with byte ranges and counts what it is asked for;
// answer, when set, goes first and may answer instead.
type mirror struct {
	*httptest.Server
	mu           sync.Mutex
	program      []byte
	asked        []string
	active, most int
	answer       func(w http.ResponseWriter, r *http.Request, n int) bool
}

func newMirror(t *testing.T, program []byte) *mirror {
	t.Helper()
	m := &mirror{program: program}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.asked = append(m.asked, r.Header.Get("Range"))
		n := len(m.asked)
		m.active++
		m.most = max(m.most, m.active)
		answer := m.answer
		m.mu.Unlock()
		defer func() { m.mu.Lock(); m.active--; m.mu.Unlock() }()
		if answer != nil && answer(w, r, n) {
			return
		}
		// Long enough for the ranges asked for at once to meet here.
		time.Sleep(5 * time.Millisecond)
		http.ServeContent(w, r, "p.exe", time.Time{}, bytes.NewReader(m.program))
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *mirror) requests() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.asked...)
}

func sample(n int) []byte {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(i*7 + i/251)
	}
	return data
}

func programRelease(program []byte, urls ...string) *updater.Release {
	sum := sha256.Sum256(program)
	return &updater.Release{
		Version: "0.1.210", Artifact: updater.Artifact{Filename: "p.exe", Size: int64(len(program))},
		Verification: &updater.Verification{DigestAlgo: "sha256", Digest: sum[:]},
		Metadata:     map[string]any{metaURLs: urls},
	}
}

// leftovers lists what a download left in dir.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestAProgramComesInRangesSeveralAtOnce(t *testing.T) {
	smallRanges(t)
	program := sample(10_500)
	m := newMirror(t, program)
	dir := filepath.Join(t.TempDir(), "update-download")
	var mu sync.Mutex
	var progress []int64
	feed := &Feed{CacheDir: dir, Progress: func(written, total int64) {
		mu.Lock()
		defer mu.Unlock()
		if total != int64(len(program)) {
			t.Errorf("total %d", total)
		}
		progress = append(progress, written)
	}}
	var out bytes.Buffer
	if err := feed.Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) {
		t.Fatal("the program arrived changed")
	}
	asked := m.requests()
	if len(asked) != 11 || asked[0] == "" {
		t.Fatalf("asked for %q", asked)
	}
	if m.most < 2 {
		t.Fatalf("at most %d ranges at once", m.most)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) == 0 || progress[len(progress)-1] != int64(len(program)) {
		t.Fatalf("progress %v", progress)
	}
	for _, written := range progress {
		if written < 0 || written > int64(len(program)) {
			t.Fatalf("progress %v", progress)
		}
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestAStoppedDownloadCarriesOnWhereItWas(t *testing.T) {
	smallRanges(t)
	program := sample(10_500)
	m := newMirror(t, program)
	dir := t.TempDir()
	rel := programRelease(program, m.URL+"/p.exe")

	// The student stops the download after five ranges.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if n <= 5 {
			return false
		}
		cancel()
		<-r.Context().Done()
		return true
	}
	feed := &Feed{CacheDir: dir}
	if err := feed.Download(ctx, rel, &bytes.Buffer{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped download: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%x.json", rel.Verification.Digest)))
	var record downloadRecord
	if err != nil || json.Unmarshal(data, &record) != nil || len(record.Done) == 0 || len(record.Done) > 5 {
		t.Fatalf("record %s %v", data, err)
	}

	// The next try asks only for the ranges still missing, and its progress
	// starts with what is there.
	m.mu.Lock()
	m.answer, m.asked = nil, nil
	m.mu.Unlock()
	var first int64 = -1
	feed.Progress = func(written, _ int64) {
		if first < 0 {
			first = written
		}
	}
	var out bytes.Buffer
	if err := feed.Download(context.Background(), rel, &out, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) {
		t.Fatal("the program arrived changed")
	}
	if asked := m.requests(); len(asked) != 11-len(record.Done) {
		t.Fatalf("%d ranges were in, the next try asked for %d", len(record.Done), len(asked))
	}
	if first != int64(len(record.Done))*1000 {
		t.Fatalf("progress started at %d", first)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestARangeGoesToTheNextMirrorWhenOneFails(t *testing.T) {
	smallRanges(t)
	program := sample(10_500)
	broken, good := newMirror(t, program), newMirror(t, program)
	broken.answer = func(w http.ResponseWriter, _ *http.Request, _ int) bool {
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return true
	}
	var out bytes.Buffer
	if err := (&Feed{}).Download(context.Background(), programRelease(program, broken.URL+"/p.exe", good.URL+"/p.exe"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) {
		t.Fatal("the program arrived changed")
	}
	// After a few failures in a row the broken mirror is left alone.
	if asked := broken.requests(); len(asked) > unhealthyAfter+parallel {
		t.Fatalf("the broken mirror was asked %d times", len(asked))
	}

	// With no mirror working, the download gives up.
	start := time.Now()
	err := (&Feed{}).Download(context.Background(), programRelease(program, broken.URL+"/p.exe"), &bytes.Buffer{}, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") || time.Since(start) > 10*time.Second {
		t.Fatalf("no mirror: %v after %s", err, time.Since(start))
	}
}

func TestAStalledRangeIsAskedForAgain(t *testing.T) {
	smallRanges(t)
	program := sample(3_500)
	m := newMirror(t, program)
	m.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if n != 1 {
			return false
		}
		// The first answer sends ten bytes and then nothing.
		w.Header().Set("Content-Range", "bytes 0-999/3500")
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(program[:10])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return true
	}
	var out bytes.Buffer
	if err := (&Feed{}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) {
		t.Fatal("the program arrived changed")
	}
	if asked := m.requests(); len(asked) != 5 {
		t.Fatalf("asked %q", asked)
	}
}

func TestAMirrorWithoutRangesSendsTheWholeProgram(t *testing.T) {
	smallRanges(t)
	program := sample(4_200)
	m := newMirror(t, program)
	m.answer = func(w http.ResponseWriter, _ *http.Request, _ int) bool {
		_, _ = w.Write(program)
		return true
	}
	var out bytes.Buffer
	if err := (&Feed{}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) {
		t.Fatal("the program arrived changed")
	}
	asked := m.requests()
	if len(asked) < 2 || asked[0] == "" || asked[len(asked)-1] != "" {
		t.Fatalf("asked %q", asked)
	}
}

func TestADownloadThatIsNotTheReleaseIsThrownAway(t *testing.T) {
	smallRanges(t)
	program := sample(2_500)
	forged := append([]byte(nil), program...)
	forged[1234] ^= 1
	m := newMirror(t, forged)
	dir := t.TempDir()
	var out bytes.Buffer
	err := (&Feed{CacheDir: dir}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil)
	if !errors.Is(err, ErrDigest) {
		t.Fatalf("forged program: %v", err)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}

	// What an earlier release left behind goes when another one downloads.
	if err := os.WriteFile(filepath.Join(dir, strings.Repeat("ab", 32)+".part"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.program = program
	if err := (&Feed{CacheDir: dir}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// useProxy has the system name proxy for every address while the test runs.
func useProxy(t *testing.T, proxy *url.URL) {
	t.Helper()
	old := systemProxy
	reset := func() {
		proxiesMu.Lock()
		proxies = map[string]proxyAnswer{}
		proxiesMu.Unlock()
	}
	systemProxy = func(*url.URL) *url.URL { return proxy }
	reset()
	t.Cleanup(func() { systemProxy = old; reset() })
}

func TestTheSystemsProxyIsUsedAndPassedOverWhenItFails(t *testing.T) {
	smallRanges(t)
	program := sample(5_000)
	m := newMirror(t, program)

	// A working proxy carries the manifest and the download.
	var mu sync.Mutex
	var through []string
	working := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		through = append(through, r.URL.String())
		mu.Unlock()
		m.Config.Handler.ServeHTTP(w, r)
	}))
	defer working.Close()
	address, _ := url.Parse(working.URL)
	useProxy(t, address)
	var out bytes.Buffer
	if err := (&Feed{}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil); err != nil || !bytes.Equal(out.Bytes(), program) {
		t.Fatalf("through the proxy: %v", err)
	}
	mu.Lock()
	if len(through) == 0 || !strings.HasPrefix(through[0], m.URL) {
		t.Fatalf("the proxy carried %q", through)
	}
	mu.Unlock()

	// A proxy that fails is passed over for a direct connection.
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no upstream", http.StatusBadGateway)
	}))
	defer failing.Close()
	address, _ = url.Parse(failing.URL)
	useProxy(t, address)
	out.Reset()
	if err := (&Feed{}).Download(context.Background(), programRelease(program, m.URL+"/p.exe"), &out, nil); err != nil || !bytes.Equal(out.Bytes(), program) {
		t.Fatalf("past a failing proxy: %v", err)
	}
	data, err := (&Feed{}).get(context.Background(), m.URL+"/p.exe", 1<<20)
	if err != nil || !bytes.Equal(data, program) {
		t.Fatalf("a document past a failing proxy: %v", err)
	}
}

// Ranges are shared between the routes to the first mirror until each has
// brought one; then the fastest takes them. A failed range tries the others.
func TestRangesGoTheFastestWay(t *testing.T) {
	tr := &transfer{
		routes:   []route{{url: "https://a/p"}, {url: "https://a/p"}, {url: "https://b/p"}},
		failures: make([]int, 3), noRange: make([]bool, 3), active: make([]int, 3), speed: make([]float64, 3),
	}
	pick := func(attempt int) int {
		r, ok := tr.pick(attempt)
		if !ok {
			t.Fatal("no route")
		}
		return r
	}
	if pick(0) != 0 {
		t.Fatal("the first range did not take the first route")
	}
	tr.active[0] = 2
	if pick(0) != 1 {
		t.Fatal("an unmeasured route got no share")
	}
	tr.speed[0], tr.active[0] = 100, 0
	if pick(0) != 1 {
		t.Fatal("the route not yet measured was passed over")
	}
	tr.speed[1] = 300
	if pick(0) != 1 {
		t.Fatal("the faster route was passed over")
	}
	tr.speed[0] = 500
	if pick(0) != 0 {
		t.Fatal("the faster route was passed over")
	}
	if pick(1) != 1 || pick(2) != 2 {
		t.Fatal("a failed range did not try the other routes")
	}
	// The first mirror's routes failing, its ranges go to the next mirror.
	tr.failures[0], tr.failures[1] = unhealthyAfter, unhealthyAfter
	if pick(0) != 2 {
		t.Fatal("the next mirror was not used")
	}
	tr.noRange[0], tr.noRange[1], tr.noRange[2] = true, true, true
	if _, ok := tr.pick(0); ok {
		t.Fatal("a route was picked where none sends ranges")
	}
}

func TestProxySettingsAreRead(t *testing.T) {
	target := func(address string) *url.URL {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	for _, tc := range []struct {
		target, list, bypass, want string
	}{
		{"https://update.touge.mom/x", "127.0.0.1:7897", "", "http://127.0.0.1:7897"},
		{"https://update.touge.mom/x", "http=127.0.0.1:1;https=127.0.0.1:2", "", "http://127.0.0.1:2"},
		{"http://update.touge.mom/x", "http=127.0.0.1:1;https=127.0.0.1:2", "", "http://127.0.0.1:1"},
		{"https://update.touge.mom/x", "http=127.0.0.1:1", "", ""},
		{"https://update.touge.mom/x", "socks=127.0.0.1:1080", "", ""},
		{"https://update.touge.mom/x", "127.0.0.1:7897", "localhost;*.touge.mom;<local>", ""},
		{"https://update.touge.mom/x", "127.0.0.1:7897", "*.example.com;192.168.*", "http://127.0.0.1:7897"},
		{"https://intranet/x", "127.0.0.1:7897", "<local>", ""},
		{"https://192.168.1.5/x", "127.0.0.1:7897", "192.168.*", ""},
		{"https://127.0.0.1:8000/x", "127.0.0.1:7897", "", ""},
		{"https://update.touge.mom/x", "", "", ""},
		{"https://update.touge.mom/x", "https://proxy.example.com:8443", "", "https://proxy.example.com:8443"},
	} {
		got := pickProxy(target(tc.target), tc.list, tc.bypass)
		if (got == nil && tc.want != "") || (got != nil && got.String() != tc.want) {
			t.Errorf("%s with %q / %q: %v, want %q", tc.target, tc.list, tc.bypass, got, tc.want)
		}
	}
	for pattern, s := range map[string]string{"*.touge.mom": "update.touge.mom", "192.168.*": "192.168.1.5", "a?c": "abc", "*": "x", "**a": "a"} {
		if !wildcard(pattern, s) {
			t.Errorf("%q does not match %q", pattern, s)
		}
	}
	for pattern, s := range map[string]string{"*.touge.mom": "touge.mom", "a?c": "ac", "abc": "abcd"} {
		if wildcard(pattern, s) {
			t.Errorf("%q matches %q", pattern, s)
		}
	}
	list, bypass := scutilProxies([]byte(`<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7891
  HTTPSProxy : 127.0.0.1
}
`))
	if list != "http=127.0.0.1:7890;https=127.0.0.1:7891" || bypass != "*.local;169.254/16" {
		t.Fatalf("scutil: %q %q", list, bypass)
	}
	// What this computer's settings say, for whoever runs the tests.
	t.Logf("system proxy for update.touge.mom: %v", osProxy(target("https://update.touge.mom/touge-mom/stable/manifest.json")))
}
