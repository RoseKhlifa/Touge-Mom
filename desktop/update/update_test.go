package update

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// The client trusts the main and the backup key, two different P-256 keys.
func TestTheClientTrustsTheMainAndTheBackupKey(t *testing.T) {
	keys := TrustedKeys()
	if len(keys) != 2 {
		t.Fatalf("%d trusted keys, want the main and the backup key", len(keys))
	}
	for i, key := range keys {
		if key.Curve.Params().Name != "P-256" {
			t.Errorf("key %d is on %s", i, key.Curve.Params().Name)
		}
	}
	if keys[0].Equal(keys[1]) {
		t.Error("the backup key is the main key")
	}
	// TrustedKeys hands out a copy.
	keys[0] = nil
	if TrustedKeys()[0] == nil {
		t.Error("the trusted keys can be changed from outside")
	}
}

func TestVersionsCompareByNumber(t *testing.T) {
	for _, bad := range []string{"", "1.2", "0.1.203.4", "v1.2.3", "01.2.3", "1.-2.3", "1.2.x", "1.2.3 ", "1234567.0.0"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	older, _ := ParseVersion("0.1.99")
	newer, _ := ParseVersion("0.1.203")
	if older.Compare(newer) != -1 || newer.Compare(older) != 1 || newer.Compare(newer) != 0 || newer.String() != "0.1.203" {
		t.Fatalf("compare %v %v", older, newer)
	}
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestSignaturesNeedATrustedKey(t *testing.T) {
	main, backup, stranger := newKey(t), newKey(t), newKey(t)
	data := []byte(`{"version":"1.0.0"}`)
	sig, err := Sign(data, backup)
	if err != nil {
		t.Fatal(err)
	}
	trusted := []*ecdsa.PublicKey{&main.PublicKey, &backup.PublicKey}
	if err := Verify(data, sig, trusted); err != nil {
		t.Fatalf("the backup key's signature: %v", err)
	}
	for name, tc := range map[string]struct {
		data, sig []byte
		keys      []*ecdsa.PublicKey
	}{
		"changed data":   {[]byte(`{"version":"9.0.0"}`), sig, trusted},
		"stranger":       {data, sig, []*ecdsa.PublicKey{&stranger.PublicKey}},
		"not base64":     {data, []byte("%%%\n"), trusted},
		"empty":          {data, nil, trusted},
		"too long":       {data, bytes.Repeat([]byte("A"), MaxSignatureBytes+1), trusted},
		"no keys at all": {data, sig, nil},
	} {
		if err := Verify(tc.data, tc.sig, tc.keys); err == nil {
			t.Errorf("%s verified", name)
		}
	}
	// The PEM forms openssl writes are read back.
	der, _ := x509.MarshalPKIXPublicKey(&main.PublicKey)
	if key, err := ParsePublicKeyPEM(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})); err != nil || !key.Equal(&main.PublicKey) {
		t.Fatalf("public PEM: %v", err)
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(main)
	sec1, _ := x509.MarshalECPrivateKey(main)
	for _, block := range []*pem.Block{{Type: "PRIVATE KEY", Bytes: pkcs8}, {Type: "EC PRIVATE KEY", Bytes: sec1}} {
		if key, err := ParsePrivateKeyPEM(pem.EncodeToMemory(block)); err != nil || !key.Equal(main) {
			t.Fatalf("%s: %v", block.Type, err)
		}
	}
}

// release is a manifest for version with one program per kind, served from
// the mirrors.
func release(version string, mirrors []string, programs map[string][]byte) *Manifest {
	m := &Manifest{
		Schema: SchemaVersion, Product: Product, Channel: ChannelStable, Version: version,
		PubDate: "2026-12-20T10:00:00Z", Notes: "## 新功能\n\n- 自动更新",
		ReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v" + version,
		Mirrors:     mirrors, Files: map[string]File{},
	}
	for kind, data := range programs {
		sum := sha256.Sum256(data)
		m.Files[kind] = File{Name: fmt.Sprintf(AssetNames[kind], version), Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	}
	return m
}

func TestManifestsAreChecked(t *testing.T) {
	good := func() *Manifest {
		return release("1.2.3", []string{"https://update.touge.mom/touge-mom/releases/v1.2.3/"}, map[string][]byte{FileWindowsAMD64: []byte("program")})
	}
	data, err := good().Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if m, err := ParseManifest(data); err != nil || m.Version != "1.2.3" {
		t.Fatalf("round trip: %v", err)
	}
	ten, hundredOne := 10, 101
	for name, change := range map[string]func(*Manifest){
		"schema":           func(m *Manifest) { m.Schema = 2 },
		"another product":  func(m *Manifest) { m.Product = "image-studio" },
		"version":          func(m *Manifest) { m.Version = "v1.2.3" },
		"date":             func(m *Manifest) { m.PubDate = "yesterday" },
		"plain http":       func(m *Manifest) { m.Mirrors = []string{"http://update.touge.mom/x/"} },
		"mirror without /": func(m *Manifest) { m.Mirrors = []string{"https://update.touge.mom/x"} },
		"no mirrors":       func(m *Manifest) { m.Mirrors = nil },
		"release page":     func(m *Manifest) { m.ReleasePage = "javascript:alert(1)" },
		"no files":         func(m *Manifest) { m.Files = nil },
		"file name": func(m *Manifest) {
			m.Files[FileWindowsAMD64] = File{Name: "../x.exe", Size: 1, SHA256: strings.Repeat("a", 64)}
		},
		"empty file": func(m *Manifest) { m.Files[FileWindowsAMD64] = File{Name: "x.exe", SHA256: strings.Repeat("a", 64)} },
		"digest": func(m *Manifest) {
			m.Files[FileWindowsAMD64] = File{Name: "x.exe", Size: 1, SHA256: strings.Repeat("A", 64)}
		},
		"rollout":          func(m *Manifest) { m.Rollout = &hundredOne },
		"minimum above it": func(m *Manifest) { m.MinimumVersion = "1.2.4" },
		"disabled kind":    func(m *Manifest) { m.Disabled = []string{"Windows"} },
		"notes too long":   func(m *Manifest) { m.Notes = strings.Repeat("x", MaxNotesBytes+1) },
	} {
		m := good()
		change(m)
		if err := m.Validate(); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	m := good()
	m.Rollout, m.MinimumVersion, m.Disabled = &ten, "1.0.0", []string{"*"}
	m.Mirrors = append(m.Mirrors, "http://127.0.0.1:8000/")
	if err := m.Validate(); err != nil {
		t.Fatalf("optional fields and a local test mirror: %v", err)
	}
	if !m.IsDisabled(FileMacOS) {
		t.Fatal("* disables every kind")
	}
	if urls := m.URLs(FileWindowsAMD64); len(urls) != 2 || urls[0] != "https://update.touge.mom/touge-mom/releases/v1.2.3/TougeMom-1.2.3-windows-amd64.exe" {
		t.Fatalf("urls %v", urls)
	}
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

func serve(t *testing.T, key *ecdsa.PrivateKey, version string, programs map[string][]byte, change func(*Manifest)) *feedServer {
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
	m := release(version, []string{s.URL + "/missing/", s.URL + "/files/"}, programs)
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
	sig, err := Sign(data, key)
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

func TestTheFeedOffersANewerSignedReleaseAndStreamsItsProgram(t *testing.T) {
	key := newKey(t)
	program := bytes.Repeat([]byte("新版本"), 50_000)
	s := serve(t, key, "0.1.210", map[string][]byte{FileWindowsAMD64: program, FileMacOS: []byte("zip")}, nil)
	var progress []int64
	feed := &Feed{Sources: []string{s.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: FileWindowsAMD64, Progress: func(written, total int64) { progress = append(progress, written) }}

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
	program := map[string][]byte{FileWindowsAMD64: []byte("program")}
	forged := serve(t, stranger, "9.9.9", program, nil)
	real := serve(t, trusted, "0.1.210", program, nil)
	empty := serve(t, trusted, "0.1.210", program, nil)
	empty.manifest, empty.signature = nil, nil
	keys := []*ecdsa.PublicKey{&trusted.PublicKey}

	feed := &Feed{Sources: []string{forged.URL + "/stable/manifest.json", real.URL + "/stable/manifest.json"}, Keys: keys, Kind: FileWindowsAMD64}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel == nil || rel.Version != "0.1.210" {
		t.Fatalf("release %+v", rel)
	}
	// A manifest changed after signing fails too.
	tampered := serve(t, trusted, "0.1.210", program, nil)
	tampered.manifest = bytes.Replace(tampered.manifest, []byte("0.1.210"), []byte("0.1.299"), 1)
	feed.Sources = []string{tampered.URL + "/stable/manifest.json"}
	if _, err := feed.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.203"}); !errors.Is(err, ErrBadSignature) {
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
	program := map[string][]byte{FileWindowsAMD64: []byte("program")}
	zero := 0

	held := serve(t, key, "0.1.210", program, func(m *Manifest) { m.Rollout = &zero })
	feed := &Feed{Sources: []string{held.URL + "/stable/manifest.json"}, Keys: keys, Kind: FileWindowsAMD64, InstallID: func() string { return "install-1" }}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel != nil {
		t.Fatal("a rollout of 0 % offered the release to an automatic check")
	}
	if rel := check(t, feed, WithManual(context.Background()), "0.1.203"); rel == nil {
		t.Fatal("a check the student asked for was held back")
	}

	required := serve(t, key, "0.1.210", program, func(m *Manifest) { m.Rollout, m.MinimumVersion = &zero, "0.1.205" })
	feed.Sources = []string{required.URL + "/stable/manifest.json"}
	if rel := check(t, feed, context.Background(), "0.1.203"); rel == nil || rel.Metadata[MetaRequired] != true {
		t.Fatalf("a version below the minimum: %+v", rel)
	}
	if rel := check(t, feed, context.Background(), "0.1.206"); rel != nil {
		t.Fatal("the rollout held back nobody above the minimum")
	}

	disabled := serve(t, key, "0.1.210", program, func(m *Manifest) { m.Disabled = []string{FileWindowsAMD64} })
	feed.Sources = []string{disabled.URL + "/stable/manifest.json"}
	rel := check(t, feed, context.Background(), "0.1.203")
	if rel == nil || rel.Metadata[MetaManual] != "disabled" || rel.Verification != nil || rel.Metadata[MetaReleasePage] != "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.210" {
		t.Fatalf("disabled kind: %+v", rel)
	}
	if err := feed.Download(context.Background(), rel, &bytes.Buffer{}, func(int64, int64) {}); err == nil {
		t.Fatal("a release without a digest was downloaded")
	}
	feed.Sources, feed.Kind = []string{held.URL + "/stable/manifest.json"}, FileWindowsARM64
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
	s := serve(t, key, "0.1.210", map[string][]byte{FileWindowsAMD64: program}, nil)
	feed := &Feed{Sources: []string{s.URL + "/stable/manifest.json"}, Keys: []*ecdsa.PublicKey{&key.PublicKey}, Kind: FileWindowsAMD64}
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
