package update

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/release"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// newRelease is a manifest for version with one program per kind, served
// from the mirrors.
func newRelease(version string, mirrors []string, programs map[string][]byte) *release.Manifest {
	m := &release.Manifest{
		Schema: release.SchemaVersion, Product: release.Product, Channel: release.ChannelStable, Version: version,
		PubDate: "2026-12-20T10:00:00Z", Notes: "## 新功能\n\n- 自动更新",
		ReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v" + version,
		Mirrors:     mirrors, Files: map[string]release.File{},
	}
	for kind, data := range programs {
		sum := sha256.Sum256(data)
		m.Files[kind] = release.File{Name: fmt.Sprintf(release.AssetNames[kind], version), Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	}
	return m
}

// feedServer serves a release: its signed manifest at /stable/manifest.json
// and its programs at /files/, the first mirror being missing.
type feedServer struct {
	*httptest.Server
	mu        sync.Mutex
	manifest  []byte
	signature []byte
	programs  map[string][]byte
	requests  []string
}

func serve(t *testing.T, key *ecdsa.PrivateKey, version string, programs map[string][]byte, change func(*release.Manifest)) *feedServer {
	t.Helper()
	s := &feedServer{programs: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.URL.Path)
		manifest, signature := s.manifest, s.signature
		s.mu.Unlock()
		switch {
		case r.URL.Path == "/stable/manifest.json" && manifest != nil:
			_, _ = w.Write(manifest)
		case r.URL.Path == "/stable/manifest.json.sig" && signature != nil:
			_, _ = w.Write(signature)
		case strings.HasPrefix(r.URL.Path, "/files/"):
			if data, ok := s.programs[strings.TrimPrefix(r.URL.Path, "/files/")]; ok {
				http.ServeContent(w, r, "program", time.Time{}, bytes.NewReader(data))
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	m := newRelease(version, []string{s.URL + "/missing/", s.URL + "/files/"}, programs)
	for kind, data := range programs {
		s.programs[m.Files[kind].Name] = data
	}
	if change != nil {
		change(m)
	}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	sig, err := release.Sign(data, key)
	if err != nil {
		t.Fatal(err)
	}
	s.manifest, s.signature = data, sig
	return s
}

func check(t *testing.T, feed *Feed, ctx context.Context, current string) *updater.Release {
	t.Helper()
	rel, err := feed.Check(ctx, updater.CheckRequest{CurrentVersion: current, Platform: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	return rel
}

// The offer carries what each version after the running one changed: the
// manifest's history, or the release's own notes when it carries none.
func TestTheOfferCarriesTheHistorySinceTheRunningVersion(t *testing.T) {
	key := newKey(t)
	programs := map[string][]byte{release.FileWindowsAMD64: []byte("program")}
	s := serve(t, key, "0.1.210", programs, func(m *release.Manifest) {
		m.History = []release.HistoryEntry{
			{Version: "0.1.210", Date: "2026-12-20", Title: "第三版", Notes: "三"},
			{Version: "0.1.205", Date: "2026-12-19", Title: "第二版", Notes: "二"},
			{Version: "0.1.203", Date: "2026-12-18", Title: "第一版", Notes: "一"},
		}
	})
	feed := &Feed{Sources: []string{s.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: release.FileWindowsAMD64}
	history, _ := check(t, feed, context.Background(), "0.1.203").Metadata[MetaHistory].([]release.HistoryEntry)
	if len(history) != 2 || history[0].Version != "0.1.210" || history[1].Notes != "二" {
		t.Fatalf("history %+v", history)
	}
	bare := serve(t, key, "0.1.210", programs, nil)
	feed = &Feed{Sources: []string{bare.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: release.FileWindowsAMD64}
	history, _ = check(t, feed, context.Background(), "0.1.203").Metadata[MetaHistory].([]release.HistoryEntry)
	if len(history) != 1 || history[0].Version != "0.1.210" || history[0].Notes != "## 新功能\n\n- 自动更新" || history[0].Date != "2026-12-20" || history[0].Title != "新功能" {
		t.Fatalf("history of a manifest without one %+v", history)
	}
}

func TestTheFeedOffersANewerSignedReleaseAndStreamsItsProgram(t *testing.T) {
	key := newKey(t)
	program := bytes.Repeat([]byte("新版本"), 50_000)
	s := serve(t, key, "0.1.210", map[string][]byte{release.FileWindowsAMD64: program, release.FileMacOS: []byte("zip")}, nil)
	var progress []int64
	feed := &Feed{Sources: []string{s.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: release.FileWindowsAMD64, Progress: func(written, total int64) { progress = append(progress, written) }}

	if rel := check(t, feed, context.Background(), "0.1.210"); rel != nil {
		t.Fatalf("the same version was offered: %+v", rel)
	}
	rel := check(t, feed, context.Background(), "0.1.203")
	if rel == nil || rel.Version != "0.1.210" || rel.Artifact.Filename != "TougeMom-0.1.210-windows-amd64.exe" || rel.Artifact.Size != int64(len(program)) || rel.Metadata[MetaRequired] != false || rel.Metadata[MetaManual] != nil {
		t.Fatalf("release %+v", rel)
	}
	sum := sha256.Sum256(program)
	if rel.Verification == nil || rel.Verification.DigestAlgo != "sha256" || !bytes.Equal(rel.Verification.Digest, sum[:]) || len(rel.Verification.Signature) != 0 {
		t.Fatalf("verification %+v", rel.Verification)
	}
	var out bytes.Buffer
	if err := feed.Download(context.Background(), rel, &out, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), program) || len(progress) == 0 || progress[len(progress)-1] != int64(len(program)) {
		t.Fatalf("downloaded %d bytes, progress %v", out.Len(), progress)
	}
	// The first mirror was asked before the one that has the file.
	if !strings.Contains(strings.Join(s.requests, " "), "/missing/TougeMom-0.1.210-windows-amd64.exe /files/TougeMom-0.1.210-windows-amd64.exe") {
		t.Fatalf("requests %v", s.requests)
	}
}

func TestAManifestThatFailsItsSignatureIsPassedOver(t *testing.T) {
	trusted, stranger := newKey(t), newKey(t)
	program := map[string][]byte{release.FileWindowsAMD64: []byte("program")}
	forged := serve(t, stranger, "9.9.9", program, nil)
	real := serve(t, trusted, "0.1.210", program, nil)
	empty := serve(t, trusted, "0.1.210", program, nil)
	empty.manifest, empty.signature = nil, nil
	keys := []*ecdsa.PublicKey{&trusted.PublicKey}

	feed := &Feed{Sources: []string{forged.URL + "/stable/manifest.json", real.URL + "/stable/manifest.json"}, Keys: keys, Kind: release.FileWindowsAMD64}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel == nil || rel.Version != "0.1.210" {
		t.Fatalf("release %+v", rel)
	}
	// A manifest changed after signing fails too.
	tampered := serve(t, trusted, "0.1.210", program, nil)
	tampered.manifest = bytes.Replace(tampered.manifest, []byte("0.1.210"), []byte("0.1.299"), 1)
	feed.Sources = []string{tampered.URL + "/stable/manifest.json"}
	if _, err := feed.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.203"}); !errors.Is(err, release.ErrBadSignature) {
		t.Fatalf("tampered manifest: %v", err)
	}
	// Nothing published anywhere is no update, not an error.
	feed.Sources = []string{empty.URL + "/stable/manifest.json"}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel != nil {
		t.Fatalf("release %+v", rel)
	}
	if _, err := (&Feed{Sources: feed.Sources}).Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.203"}); err == nil {
		t.Fatal("a feed without keys checked")
	}
}

func TestRolloutsMinimumsAndDisabledKinds(t *testing.T) {
	key := newKey(t)
	keys := []*ecdsa.PublicKey{&key.PublicKey}
	program := map[string][]byte{release.FileWindowsAMD64: []byte("program")}
	zero := 0

	held := serve(t, key, "0.1.210", program, func(m *release.Manifest) { m.Rollout = &zero })
	feed := &Feed{Sources: []string{held.URL + "/stable/manifest.json"}, Keys: keys, Kind: release.FileWindowsAMD64, InstallID: func() string { return "install-1" }}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel != nil {
		t.Fatal("a rollout of 0 % offered the release to an automatic check")
	}
	if rel := check(t, feed, WithManual(context.Background()), "0.1.203"); rel == nil {
		t.Fatal("a check the student asked for was held back")
	}

	required := serve(t, key, "0.1.210", program, func(m *release.Manifest) { m.Rollout, m.MinimumVersion = &zero, "0.1.205" })
	feed.Sources = []string{required.URL + "/stable/manifest.json"}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel == nil || rel.Metadata[MetaRequired] != true {
		t.Fatalf("a version below the minimum: %+v", rel)
	}
	if rel := check(t, feed, context.Background(), "0.1.206"); rel != nil {
		t.Fatal("the rollout held back nobody above the minimum")
	}

	disabled := serve(t, key, "0.1.210", program, func(m *release.Manifest) { m.Disabled = []string{release.FileWindowsAMD64} })
	feed.Sources = []string{disabled.URL + "/stable/manifest.json"}
	rel := check(t, feed, context.Background(), "0.1.203")
	if rel == nil || rel.Metadata[MetaManual] != "disabled" || rel.Verification != nil || rel.Metadata[MetaReleasePage] != "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.210" {
		t.Fatalf("disabled kind: %+v", rel)
	}
	if err := feed.Download(context.Background(), rel, &bytes.Buffer{}, func(int64, int64) {}); err == nil {
		t.Fatal("a release without a digest was downloaded")
	}
	feed.Sources, feed.Kind = []string{held.URL + "/stable/manifest.json"}, release.FileWindowsARM64
	if rel := check(t, feed, WithManual(context.Background()), "0.1.203"); rel == nil || rel.Metadata[MetaManual] != "no-file" {
		t.Fatalf("a kind the release has no program for: %+v", rel)
	}

	// Installations split by number, the same way every time.
	in := 0
	for i := range 1000 {
		id := fmt.Sprintf("install-%d", i)
		if inRollout(id, "0.1.210", 30) {
			in++
		}
		if inRollout(id, "0.1.210", 30) != inRollout(id, "0.1.210", 30) || !inRollout(id, "0.1.210", 100) || inRollout(id, "0.1.210", 0) {
			t.Fatal("rollout is not stable")
		}
	}
	if in < 230 || in > 370 {
		t.Fatalf("30 %% rollout took %d of 1000", in)
	}
}

func TestDownloadsStopAtTheReleasesSize(t *testing.T) {
	key := newKey(t)
	program := []byte("the real program")
	s := serve(t, key, "0.1.210", map[string][]byte{release.FileWindowsAMD64: program}, nil)
	feed := &Feed{Sources: []string{s.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: release.FileWindowsAMD64}
	rel := check(t, feed, context.Background(), "0.1.203")

	defer func(old time.Duration) { retryWait, retryWaitMax = old, old }(retryWait)
	retryWait, retryWaitMax = time.Millisecond, time.Millisecond
	s.mu.Lock()
	s.programs[rel.Artifact.Filename] = []byte("a longer program than the release says")
	s.mu.Unlock()
	if err := feed.Download(context.Background(), rel, &bytes.Buffer{}, func(int64, int64) {}); err == nil {
		t.Fatal("a longer download was accepted")
	}

	// A mirror that stops sending is given up on, for the next one.
	s.mu.Lock()
	s.programs[rel.Artifact.Filename] = program
	s.mu.Unlock()
	stall := make(chan struct{})
	defer close(stall)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(program)))
		_, _ = w.Write(program[:4])
		w.(http.Flusher).Flush()
		select {
		case <-stall:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer func(old time.Duration) { stallTimeout = old }(stallTimeout)
	stallTimeout = 100 * time.Millisecond
	rel.Metadata[metaURLs] = []string{slow.URL + "/x.exe", s.URL + "/files/" + rel.Artifact.Filename}
	var out bytes.Buffer
	if err := feed.Download(context.Background(), rel, &out, func(int64, int64) {}); err != nil || !bytes.Equal(out.Bytes(), program) {
		t.Fatalf("past a stalled mirror: %v, %q", err, out.Bytes())
	}
	// With every mirror stalled, the download gives up.
	rel.Metadata[metaURLs] = []string{slow.URL + "/x.exe"}
	start := time.Now()
	err := feed.Download(context.Background(), rel, &bytes.Buffer{}, func(int64, int64) {})
	if err == nil || !strings.Contains(err.Error(), "no data") || time.Since(start) > 5*time.Second {
		t.Fatalf("stalled download: %v after %s", err, time.Since(start))
	}
}
