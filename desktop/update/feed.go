package update

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	// DefaultBaseURL is the Cloudflare R2 bucket's address for 头歌妈妈.
	DefaultBaseURL = "https://update.touge.mom/touge-mom"
	// GitHubManifestURL is the copy of the manifest attached to the newest
	// GitHub release, used when R2 cannot be reached.
	GitHubManifestURL = "https://github.com/RoseKhlifa/Touge-Mom/releases/latest/download/update-manifest.json"

	// fetchTimeout bounds reading one manifest and its signature, and
	// routeTimeout one try at either, so that a proxy that does not answer
	// leaves time to go directly.
	fetchTimeout = time.Minute
	routeTimeout = 20 * time.Second
)

// stallTimeout gives up on a request that has received nothing for this
// long; its range is asked for again. Tests shorten it.
var stallTimeout = 30 * time.Second

// ManifestURL is the stable manifest under a base address such as
// DefaultBaseURL.
func ManifestURL(base string) string { return strings.TrimRight(base, "/") + "/stable/manifest.json" }

// Kind is the kind of installation for an operating system and processor, or
// "" where the program cannot update itself.
func Kind(goos, goarch string) string {
	switch {
	case goos == "windows" && goarch == "amd64":
		return FileWindowsAMD64
	case goos == "windows" && goarch == "arm64":
		return FileWindowsARM64
	case goos == "darwin":
		return FileMacOS
	}
	return ""
}

// Keys of the Metadata of a release Feed.Check returns.
const (
	// MetaRequired is true when the running version is below the manifest's
	// minimum and must update.
	MetaRequired = "touge.required"
	// MetaManual says why this installation must update by hand from the
	// release page ("disabled" or "no-file"); absent when it can update itself.
	MetaManual = "touge.manual"
	// MetaReleasePage is the release's page.
	MetaReleasePage = "touge.releasePage"
	metaURLs        = "touge.urls"
)

// Feed is the update source Wails' updater asks (updater.Provider): it finds
// the newest signed manifest and streams the program it names.
type Feed struct {
	// Sources are the manifest addresses, tried in order; each signature is
	// at the same address followed by ".sig".
	Sources []string
	// Keys verify the manifest's signature (TrustedKeys).
	Keys []*ecdsa.PublicKey
	// Kind is this installation's kind (Kind(runtime.GOOS, runtime.GOARCH)).
	Kind string
	// InstallID returns the installation's random number, which places it in
	// a staged rollout; nil counts as empty.
	InstallID func() string
	// Progress, when set, receives the download's progress.
	Progress func(written, total int64)
	// CacheDir keeps an unfinished download for the next attempt; without
	// it, every attempt starts over.
	CacheDir string
	// Client, when set, is the only HTTP client used; nil goes through the
	// system's proxy, if any, and directly.
	Client *http.Client
}

// Name implements updater.Provider.
func (f *Feed) Name() string { return "touge-mom" }

type manualCheck struct{}

// WithManual marks a check the student asked for: it is not held back by a
// staged rollout.
func WithManual(ctx context.Context) context.Context {
	return context.WithValue(ctx, manualCheck{}, true)
}

// IsManual reports whether ctx belongs to a check the student asked for.
func IsManual(ctx context.Context) bool {
	manual, _ := ctx.Value(manualCheck{}).(bool)
	return manual
}

// Check implements updater.Provider. It returns nil when no manifest names a
// newer version for this installation.
func (f *Feed) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	current, err := ParseVersion(req.CurrentVersion)
	if err != nil {
		return nil, err
	}
	m, err := f.Latest(ctx)
	if err != nil || m == nil {
		return nil, err
	}
	return f.offer(ctx, m, current, req), nil
}

// Latest returns the first manifest whose signature verifies, trying the
// sources in order; nil when none is published yet.
func (f *Feed) Latest(ctx context.Context) (*Manifest, error) {
	if len(f.Keys) == 0 {
		return nil, errors.New("update: no trusted keys")
	}
	var failures []error
	for _, source := range f.Sources {
		m, err := f.fetch(ctx, source)
		if err == nil && m != nil {
			return m, nil
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", source, err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	if len(failures) == 0 {
		return nil, nil
	}
	return nil, errors.Join(failures...)
}

// fetch reads one source's manifest and checks its signature; nil, nil
// means the source has no manifest.
func (f *Feed) fetch(ctx context.Context, source string) (*Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	data, err := f.get(ctx, source, MaxManifestBytes)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sig, err := f.get(ctx, source+".sig", MaxSignatureBytes)
	if err != nil {
		return nil, fmt.Errorf("signature: %w", err)
	}
	if err := Verify(data, sig, f.Keys); err != nil {
		return nil, err
	}
	return ParseManifest(data)
}

func (f *Feed) offer(ctx context.Context, m *Manifest, current Version, req updater.CheckRequest) *updater.Release {
	if m.ParsedVersion().Compare(current) <= 0 {
		return nil
	}
	required := false
	if m.MinimumVersion != "" {
		minimum, _ := ParseVersion(m.MinimumVersion)
		required = current.Compare(minimum) < 0
	}
	if m.Rollout != nil && !required && !IsManual(ctx) && !inRollout(f.installID(), m.Version, *m.Rollout) {
		return nil
	}
	published, _ := time.Parse(time.RFC3339, m.PubDate)
	rel := &updater.Release{
		Version:     m.Version,
		Channel:     m.Channel,
		Name:        "头歌妈妈 " + m.Version,
		Notes:       m.Notes,
		PublishedAt: published,
		Metadata:    map[string]any{MetaRequired: required, MetaReleasePage: m.ReleasePage},
	}
	file, ok := m.Files[f.Kind]
	switch {
	case f.Kind == "" || !ok:
		rel.Metadata[MetaManual] = "no-file"
	case m.IsDisabled(f.Kind):
		rel.Metadata[MetaManual] = "disabled"
	default:
		digest, _ := hex.DecodeString(file.SHA256)
		rel.Artifact = updater.Artifact{Filename: file.Name, Size: file.Size, Platform: req.Platform, Arch: req.Arch}
		rel.Verification = &updater.Verification{DigestAlgo: "sha256", Digest: digest}
		rel.Metadata[metaURLs] = m.URLs(f.Kind)
	}
	return rel
}

func (f *Feed) installID() string {
	if f.InstallID == nil {
		return ""
	}
	return f.InstallID()
}

// inRollout places an installation in a rollout of percent: the same
// installation and version always land on the same side.
func inRollout(installID, version string, percent int) bool {
	if percent >= 100 {
		return true
	}
	if percent <= 0 {
		return false
	}
	sum := sha256.Sum256([]byte("touge-mom rollout\x00" + installID + "\x00" + version))
	return int(binary.BigEndian.Uint16(sum[:2])%100) < percent
}

var errNotFound = errors.New("not found")

// get reads a small document of at most limit bytes, through the system's
// proxy first when it has one and directly when that fails.
func (f *Feed) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	var failures []error
	for _, r := range f.routes(address) {
		data, err := r.get(ctx, limit)
		if err == nil || errors.Is(err, errNotFound) || ctx.Err() != nil {
			return data, err
		}
		failures = append(failures, fmt.Errorf("%s: %w", r.name, err))
	}
	return nil, errors.Join(failures...)
}

func (r route) get(ctx context.Context, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, routeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return nil, err
	}
	// The manifest changes with every release; a cached copy would hide it.
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, statusError(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return data, nil
}

// statusError is a mirror's answer other than the document.
type statusError int

func (s statusError) Error() string { return fmt.Sprintf("HTTP %d", int(s)) }

// route is one way to an address: through a proxy or directly.
type route struct {
	name   string
	url    string
	client *http.Client
}

// routes are the ways to address: through the proxy the environment or the
// system names, if any, then directly; only Client when it is set.
func (f *Feed) routes(address string) []route {
	host := address
	if u, err := url.Parse(address); err == nil {
		host = u.Host
	}
	if f.Client != nil {
		return []route{{name: host, url: address, client: f.Client}}
	}
	var out []route
	if proxy := proxyFor(address); proxy != nil {
		out = append(out, route{name: host + " via " + proxy.Host, url: address, client: clientFor(proxy)})
	}
	return append(out, route{name: host, url: address, client: clientFor(nil)})
}

var (
	clientsMu sync.Mutex
	clients   = map[string]*http.Client{}
)

// clientFor is the client that goes through proxy, or directly when it is
// nil. It bounds connecting and waiting for an answer but not a whole
// download, which a slow connection may need minutes for; downloads watch
// for a stall instead. It speaks HTTP/1.1, so that the ranges a download
// asks for at once each get a connection of their own rather than sharing
// one, which is what was slow.
func clientFor(proxy *url.URL) *http.Client {
	key := ""
	if proxy != nil {
		key = proxy.String()
	}
	clientsMu.Lock()
	defer clientsMu.Unlock()
	if c := clients[key]; c != nil {
		return c
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   parallel + 2,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	c := &http.Client{Transport: transport}
	clients[key] = c
	return c
}
