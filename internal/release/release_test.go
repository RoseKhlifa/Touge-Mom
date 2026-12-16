package release

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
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

// sample is a manifest for version with one program per kind, served from
// the mirrors.
func sample(version string, mirrors []string, programs map[string][]byte) *Manifest {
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
		return sample("1.2.3", []string{"https://update.touge.mom/touge-mom/releases/v1.2.3/"}, map[string][]byte{FileWindowsAMD64: []byte("program")})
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

// Installers, listed for the website since 0.1.220, are checked like the
// programs; a manifest without them still passes, and so does one with a
// field this version does not know, which a later version may add.
func TestInstallersAreOptionalAndChecked(t *testing.T) {
	m := sample("1.2.3", []string{"https://update.touge.mom/touge-mom/releases/v1.2.3/", "https://github.com/RoseKhlifa/Touge-Mom/releases/download/v1.2.3/"}, map[string][]byte{FileWindowsAMD64: []byte("program")})
	if err := m.Validate(); err != nil {
		t.Fatalf("without installers: %v", err)
	}
	setup := File{Name: fmt.Sprintf(InstallerNames[InstallerWindows], "1.2.3"), Size: 22444562, SHA256: strings.Repeat("b", 64)}
	m.Installers = map[string]File{InstallerWindows: setup}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(data)
	if err != nil || parsed.Installers[InstallerWindows] != setup {
		t.Fatalf("round trip: %+v %v", parsed, err)
	}
	if got := parsed.Locations(setup); len(got) != 2 || got[0] != "https://update.touge.mom/touge-mom/releases/v1.2.3/TougeMom-1.2.3-windows-setup.exe" || got[1] != "https://github.com/RoseKhlifa/Touge-Mom/releases/download/v1.2.3/TougeMom-1.2.3-windows-setup.exe" {
		t.Fatalf("locations %v", got)
	}
	for name, installers := range map[string]map[string]File{
		"kind":   {"Windows Setup": setup},
		"name":   {InstallerWindows: {Name: "../setup.exe", Size: 1, SHA256: setup.SHA256}},
		"size":   {InstallerWindows: {Name: setup.Name, SHA256: setup.SHA256}},
		"digest": {InstallerWindows: {Name: setup.Name, Size: 1, SHA256: "B" + setup.SHA256[1:]}},
	} {
		m.Installers = installers
		if err := m.Validate(); err == nil {
			t.Errorf("installer %s passed", name)
		}
	}
	future := bytes.Replace(data, []byte(`"files": {`), []byte(`"later": {"anything": true}, "files": {`), 1)
	if bytes.Equal(future, data) {
		t.Fatal("the manifest has no files object to put a field before")
	}
	if _, err := ParseManifest(future); err != nil {
		t.Fatalf("a field this version does not know: %v", err)
	}
}
