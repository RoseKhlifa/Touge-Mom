package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"educoder-cli/internal/release"
)

// The release workflow's steps: build from the release files, sign, verify
// with the keys the client trusts, and compare with what is published.
func TestTheReleaseWorkflowBuildsSignsAndChecksAManifest(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	keyFile := filepath.Join(dir, "main.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	trusted := []*ecdsa.PublicKey{&key.PublicKey}
	assets := filepath.Join(dir, "assets")
	_ = os.Mkdir(assets, 0o755)
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(assets, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("TougeMom-0.1.210-windows-amd64.exe", "x64")
	write("TougeMom-0.1.210-windows-arm64.exe", "arm64")
	write("TougeMom-0.1.210-windows-setup.exe", "installer, not an update")
	notes := filepath.Join(dir, "notes.md")
	_ = os.WriteFile(notes, []byte("## 新功能\r\n\r\n- 自动更新\r\n"), 0o644)
	manifest, sig := filepath.Join(dir, "manifest.json"), filepath.Join(dir, "manifest.json.sig")
	buildArgs := []string{"build", "--assets", assets, "--version", "0.1.210", "--pub-date", "2026-12-20T10:00:00Z",
		"--release-page", "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.210", "--notes-file", notes,
		"--mirror", "https://update.touge.mom/touge-mom/releases/v0.1.210", "--mirror", "https://github.com/RoseKhlifa/Touge-Mom/releases/download/v0.1.210/",
		"--out", manifest}

	var out bytes.Buffer
	if err := run(buildArgs, &out, trusted); err == nil || !strings.Contains(err.Error(), "TougeMom-0.1.210-macos.zip") {
		t.Fatalf("a release without the macOS program: %v", err)
	}
	write("TougeMom-0.1.210-macos.zip", "app")
	if err := run(buildArgs, &out, trusted); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(manifest)
	m, err := release.ParseManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 3 || m.Files[release.FileWindowsARM64].Size != 5 || m.Notes != "## 新功能\n\n- 自动更新" || m.Mirrors[0] != "https://update.touge.mom/touge-mom/releases/v0.1.210/" || m.Rollout != nil {
		t.Fatalf("manifest %+v", m)
	}
	// The version history up to the release goes with it, from history.md.
	if want := release.ForManifest(release.History(), m.ParsedVersion()); len(want) == 0 || !slices.Equal(m.History, want) {
		t.Fatalf("history %+v, want %+v", m.History, want)
	}
	// The installers present are listed for the website; one missing is no
	// reason to hold back the update.
	if setup := m.Installers[release.InstallerWindows]; len(m.Installers) != 1 || setup.Name != "TougeMom-0.1.210-windows-setup.exe" || setup.Size != int64(len("installer, not an update")) {
		t.Fatalf("installers %+v", m.Installers)
	}
	write("TougeMom-0.1.210-macos.dmg", "disk image")
	if err := run(buildArgs, &out, trusted); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(manifest)
	if m, err = release.ParseManifest(data); err != nil || len(m.Installers) != 2 || m.Installers[release.InstallerMacOS].Size != int64(len("disk image")) {
		t.Fatalf("installers %+v: %v", m.Installers, err)
	}

	if err := run([]string{"sign", "--in", manifest, "--out", sig, "--key-file", keyFile}, &out, trusted); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_UPDATE_KEY", "not a key")
	if err := run([]string{"sign", "--in", manifest, "--out", sig + "2", "--key-env", "TEST_UPDATE_KEY"}, &out, trusted); err == nil {
		t.Fatal("signed with a broken key")
	}
	out.Reset()
	if err := run([]string{"verify", "--in", manifest, "--sig", sig}, &out, trusted); err != nil || !strings.Contains(out.String(), "0.1.210") {
		t.Fatalf("verify: %v %s", err, out.String())
	}
	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := run([]string{"verify", "--in", manifest, "--sig", sig}, &out, []*ecdsa.PublicKey{&stranger.PublicKey}); err == nil {
		t.Fatal("a key the client does not trust verified")
	}

	for _, tc := range []struct{ version, live, want string }{
		{"0.1.211", manifest, "publish"},
		{"0.1.210", manifest, "publish"}, // again, say with another rollout
		{"0.1.209", manifest, "keep"},
		{"0.1.209", filepath.Join(dir, "none.json"), "publish"},
	} {
		out.Reset()
		if err := run([]string{"compare", "--version", tc.version, "--manifest", tc.live, "--sig", tc.live + ".sig"}, &out, trusted); err != nil || strings.TrimSpace(out.String()) != tc.want {
			t.Errorf("compare %s with %s: %q %v", tc.version, filepath.Base(tc.live), out.String(), err)
		}
	}
	// A published manifest the clients would refuse is replaced.
	out.Reset()
	if err := run([]string{"compare", "--version", "0.1.200", "--manifest", manifest, "--sig", sig}, &out, []*ecdsa.PublicKey{&stranger.PublicKey}); err != nil || strings.TrimSpace(out.String()) != "publish" {
		t.Fatalf("unverifiable live manifest: %q %v", out.String(), err)
	}
}

// notes prints a version's notes from the version history, for its tag.
func TestNotesComeFromTheVersionHistory(t *testing.T) {
	newest := release.History()[0]
	var out bytes.Buffer
	if err := run([]string{"notes", "--version", newest.Version}, &out, nil); err != nil || out.String() != newest.Notes+"\n" {
		t.Fatalf("notes of %s: %v\n%s", newest.Version, err, out.String())
	}
	if err := run([]string{"notes", "--version", "0.0.1"}, &out, nil); err == nil {
		t.Fatal("notes of a version the history does not list")
	}
}

func TestNotesTooLongForTheManifestAreCutAtALine(t *testing.T) {
	if got := trimNotes("## 新功能\r\n- 自动更新\r\n"); got != "## 新功能\n- 自动更新" {
		t.Fatalf("short notes = %q", got)
	}
	line := strings.Repeat("头歌", 100) + "\n"
	long := strings.Repeat(line, release.MaxNotesBytes/len(line)+10)
	got := trimNotes(long)
	if len(got) > release.MaxNotesBytes || !strings.HasSuffix(got, notesCut) {
		t.Fatalf("cut notes: %d bytes, ending %q", len(got), got[len(got)-40:])
	}
	if body := strings.TrimSuffix(got, notesCut); !strings.HasSuffix(body, "头歌") || strings.Count(body, "\n")+1 != strings.Count(body, line[:len(line)-1]) {
		t.Fatal("the notes were not cut at the end of a line")
	}
	// One endless line is cut between characters.
	got = trimNotes(strings.Repeat("头", release.MaxNotesBytes))
	if len(got) > release.MaxNotesBytes || !strings.HasSuffix(got, notesCut) || !utf8.ValidString(got) {
		t.Fatalf("one line: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
	m := &release.Manifest{Schema: release.SchemaVersion, Product: release.Product, Channel: release.ChannelStable, Version: "0.1.210",
		PubDate: "2026-12-09T10:00:00Z", Notes: got, ReleasePage: "https://github.com/RoseKhlifa/Touge-Mom/releases/tag/v0.1.210",
		Mirrors: []string{"https://update.touge.mom/touge-mom/releases/v0.1.210/"},
		Files:   map[string]release.File{release.FileWindowsAMD64: {Name: "TougeMom-0.1.210-windows-amd64.exe", Size: 1, SHA256: strings.Repeat("a", 64)}}}
	if err := m.Validate(); err != nil {
		t.Fatalf("a manifest with cut notes: %v", err)
	}
}
