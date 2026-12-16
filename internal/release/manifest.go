package release

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// SchemaVersion is the manifest layout this package reads. Optional fields
	// may be added without changing it; clients ignore fields they do not know.
	SchemaVersion = 1
	// Product names 头歌妈妈's manifests, so a manifest signed for anything
	// else is never taken for one.
	Product = "touge-mom"
	// ChannelStable is the only release channel.
	ChannelStable = "stable"

	// MaxManifestBytes bounds what a client reads for a manifest, and
	// MaxSignatureBytes for its signature.
	MaxManifestBytes  = 1 << 20
	MaxSignatureBytes = 4 << 10
	maxFileSize       = 1 << 30
	MaxNotesBytes     = 64 << 10
	maxMirrors        = 5
)

// Where releases are published.
const (
	// DefaultBaseURL is the Cloudflare R2 bucket's address for 头歌妈妈.
	DefaultBaseURL = "https://update.touge.mom/touge-mom"
	// GitHubManifestURL is the copy of the manifest attached to the newest
	// GitHub release, used when R2 cannot be reached.
	GitHubManifestURL = "https://github.com/RoseKhlifa/Touge-Mom/releases/latest/download/update-manifest.json"
)

// ManifestURL is the stable manifest under a base address such as
// DefaultBaseURL; its signature is at the same address followed by ".sig".
func ManifestURL(base string) string { return strings.TrimRight(base, "/") + "/stable/manifest.json" }

// Sources are the addresses of the published manifest, in the order to try
// them.
func Sources() []string { return []string{ManifestURL(DefaultBaseURL), GitHubManifestURL} }

// The kinds of installation, each updated with its own program.
const (
	// FileWindowsAMD64 and FileWindowsARM64 are the Windows program, which
	// replaces both the installed copy and the one run without installing.
	FileWindowsAMD64 = "windows-amd64"
	FileWindowsARM64 = "windows-arm64"
	// FileMacOS is a zip of 头歌妈妈.app, universal for Apple silicon and Intel.
	FileMacOS = "macos-universal"
)

// AssetNames maps each kind of installation to the name of its file in a
// release; %s is the version.
var AssetNames = map[string]string{
	FileWindowsAMD64: "TougeMom-%s-windows-amd64.exe",
	FileWindowsARM64: "TougeMom-%s-windows-arm64.exe",
	FileMacOS:        "TougeMom-%s-macos.zip",
}

// The installers a computer without 头歌妈妈 starts from, which the website
// offers for download; an installation updates with its program above.
const (
	// InstallerWindows installs for the current user, on x64 and ARM64.
	InstallerWindows = "windows-setup"
	// InstallerMacOS is a disk image of 头歌妈妈.app, universal.
	InstallerMacOS = "macos-dmg"
)

// InstallerNames maps each installer to the name of its file in a release;
// %s is the version.
var InstallerNames = map[string]string{
	InstallerWindows: "TougeMom-%s-windows-setup.exe",
	InstallerMacOS:   "TougeMom-%s-macos.dmg",
}

// Manifest describes the newest release on a channel.
type Manifest struct {
	Schema  int    `json:"schema"`
	Product string `json:"product"`
	Channel string `json:"channel"`
	Version string `json:"version"`
	// PubDate is when the release was published, RFC 3339.
	PubDate string `json:"pubDate"`
	// Notes are the release notes in Markdown.
	Notes       string `json:"notes"`
	ReleasePage string `json:"releasePage"`
	// MinimumVersion, when set, is the oldest version that may keep running:
	// older ones must update, and the rollout does not hold them back.
	MinimumVersion string `json:"minimumVersion,omitempty"`
	// Rollout, when set, is the percentage of installations that receive
	// the release from an automatic check, chosen by installation.
	Rollout *int `json:"rollout,omitempty"`
	// Disabled lists the kinds of installation that must not update in the
	// program and are sent to the release page instead; "*" is every kind.
	Disabled []string `json:"disabled,omitempty"`
	// Mirrors are the base URLs the files are downloaded from, in order.
	Mirrors []string        `json:"mirrors"`
	Files   map[string]File `json:"files"`
	// Installers are the installers by kind (InstallerNames), listed since
	// 0.1.220 for the website; clients update with Files and pass them over.
	Installers map[string]File `json:"installers,omitempty"`
	// History, since 0.1.220, is the newest part of the version history
	// (history.md) up to this release, newest first: an update window lists
	// every version between the running one and this, and the website shows
	// it. Changes reads it.
	History []HistoryEntry `json:"history,omitempty"`
}

// File is one file of a release.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

var (
	fileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,199}$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	keyPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// ParseManifest decodes and checks a manifest. Its signature must have been
// verified first: the checks catch a broken release, not a forged one.
func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) > MaxManifestBytes {
		return nil, fmt.Errorf("manifest is larger than %d bytes", MaxManifestBytes)
	}
	var m Manifest
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Marshal writes the manifest as indented JSON with a final newline, the
// bytes that are then signed.
func (m *Manifest) Marshal() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Validate checks every field a client relies on.
func (m *Manifest) Validate() error {
	if m.Schema != SchemaVersion {
		return fmt.Errorf("unsupported manifest schema %d", m.Schema)
	}
	if m.Product != Product {
		return fmt.Errorf("manifest is for %q, not %q", m.Product, Product)
	}
	if !keyPattern.MatchString(m.Channel) {
		return fmt.Errorf("invalid channel %q", m.Channel)
	}
	version, err := ParseVersion(m.Version)
	if err != nil {
		return err
	}
	if _, err := time.Parse(time.RFC3339, m.PubDate); err != nil {
		return fmt.Errorf("invalid pubDate %q", m.PubDate)
	}
	if len(m.Notes) > MaxNotesBytes {
		return fmt.Errorf("notes are longer than %d bytes", MaxNotesBytes)
	}
	if err := checkURL(m.ReleasePage); err != nil {
		return fmt.Errorf("releasePage: %w", err)
	}
	if m.MinimumVersion != "" {
		minimum, err := ParseVersion(m.MinimumVersion)
		if err != nil {
			return fmt.Errorf("minimumVersion: %w", err)
		}
		if minimum.Compare(version) > 0 {
			return fmt.Errorf("minimumVersion %s is newer than the release %s", m.MinimumVersion, m.Version)
		}
	}
	if m.Rollout != nil && (*m.Rollout < 0 || *m.Rollout > 100) {
		return fmt.Errorf("rollout %d is not a percentage", *m.Rollout)
	}
	for _, kind := range m.Disabled {
		if kind != "*" && !keyPattern.MatchString(kind) {
			return fmt.Errorf("invalid disabled kind %q", kind)
		}
	}
	if len(m.Mirrors) == 0 || len(m.Mirrors) > maxMirrors {
		return fmt.Errorf("a manifest needs 1 to %d mirrors", maxMirrors)
	}
	for _, mirror := range m.Mirrors {
		if !strings.HasSuffix(mirror, "/") {
			return fmt.Errorf("mirror %q must end with /", mirror)
		}
		if err := checkURL(mirror); err != nil {
			return fmt.Errorf("mirror: %w", err)
		}
	}
	if len(m.Files) == 0 {
		return fmt.Errorf("manifest lists no files")
	}
	if err := checkFiles(m.Files); err != nil {
		return err
	}
	if err := checkFiles(m.Installers); err != nil {
		return fmt.Errorf("installers: %w", err)
	}
	return checkHistory(m.History, &version)
}

func checkFiles(files map[string]File) error {
	for kind, file := range files {
		if !keyPattern.MatchString(kind) {
			return fmt.Errorf("invalid file kind %q", kind)
		}
		if !fileNamePattern.MatchString(file.Name) {
			return fmt.Errorf("%s: invalid file name %q", kind, file.Name)
		}
		if file.Size <= 0 || file.Size > maxFileSize {
			return fmt.Errorf("%s: invalid size %d", kind, file.Size)
		}
		if !sha256Pattern.MatchString(file.SHA256) {
			return fmt.Errorf("%s: sha256 must be 64 lowercase hex digits", kind)
		}
	}
	return nil
}

// ParsedVersion is the manifest's version; Validate has checked it.
func (m *Manifest) ParsedVersion() Version {
	v, _ := ParseVersion(m.Version)
	return v
}

// URLs lists where the program of a kind of installation can be downloaded,
// in the mirrors' order.
func (m *Manifest) URLs(kind string) []string {
	file, ok := m.Files[kind]
	if !ok {
		return nil
	}
	return m.Locations(file)
}

// Locations lists where a file of the release can be downloaded, in the
// mirrors' order.
func (m *Manifest) Locations(file File) []string {
	out := make([]string, 0, len(m.Mirrors))
	for _, mirror := range m.Mirrors {
		out = append(out, mirror+url.PathEscape(file.Name))
	}
	return out
}

// IsDisabled reports whether a kind of installation must update by hand.
func (m *Manifest) IsDisabled(kind string) bool {
	return slices.Contains(m.Disabled, "*") || slices.Contains(m.Disabled, kind)
}

// checkURL accepts https addresses, and plain http only on this computer for
// testing a release locally.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("invalid address %q", raw)
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && isLoopback(u.Hostname()):
		return nil
	}
	return fmt.Errorf("address %q is not https", raw)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
