package update

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	// DefaultBaseURL is the Cloudflare R2 bucket's address for 头歌妈妈.
	DefaultBaseURL = "https://update.touge.mom/touge-mom"
	// GitHubManifestURL is the copy of the manifest attached to the newest
	// GitHub release, used when R2 cannot be reached.
	GitHubManifestURL = "https://github.com/RoseKhlifa/Touge-Mom/releases/latest/download/update-manifest.json"

	// fetchTimeout bounds reading one manifest and its signature.
	fetchTimeout = 30 * time.Second
)

// stallTimeout abandons a download that has received nothing for this long;
// the next check starts it again. Tests shorten it.
var stallTimeout = time.Minute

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
	// Progress, when set, also receives the download's progress.
	Progress func(written, total int64)
	// Client is the HTTP client; nil selects one with timeouts.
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

// Download implements updater.Provider: it streams the release's program
// from the first mirror that answers. Wails checks the bytes against the
// signed digest as they arrive.
func (f *Feed) Download(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	// Wails installs a release without a digest unchecked, so this never
	// streams one.
	if rel == nil || rel.Verification == nil || rel.Verification.DigestAlgo != "sha256" || len(rel.Verification.Digest) != sha256.Size {
		return errors.New("update: the release carries no digest")
	}
	urls, _ := rel.Metadata[metaURLs].([]string)
	if len(urls) == 0 || rel.Artifact.Size <= 0 {
		return errors.New("update: the release has no program for this installation")
	}
	var failures []error
	for _, u := range urls {
		started, err := f.download(ctx, u, rel.Artifact.Size, dst, onProgress)
		if err == nil {
			return nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", u, err))
		// Bytes already written cannot be taken back; the next check retries.
		if started || ctx.Err() != nil {
			break
		}
	}
	return errors.Join(failures...)
}

func (f *Feed) download(ctx context.Context, address string, size int64, dst io.Writer, onProgress func(int64, int64)) (started bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := f.client().Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != size {
		return false, fmt.Errorf("the server sends %d bytes, the release has %d", resp.ContentLength, size)
	}
	stalled := time.AfterFunc(stallTimeout, cancel)
	defer stalled.Stop()
	buf := make([]byte, 64<<10)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			stalled.Reset(stallTimeout)
			if written+int64(n) > size {
				return true, errors.New("the download is longer than the release")
			}
			if _, err := dst.Write(buf[:n]); err != nil {
				return true, err
			}
			written += int64(n)
			if onProgress != nil {
				onProgress(written, size)
			}
			if f.Progress != nil {
				f.Progress(written, size)
			}
		}
		if readErr == io.EOF {
			if written != size {
				return written > 0, fmt.Errorf("the download ended after %d of %d bytes", written, size)
			}
			return true, nil
		}
		if readErr != nil {
			if ctx.Err() != nil && written < size {
				readErr = fmt.Errorf("no data for %s: %w", stallTimeout, readErr)
			}
			return written > 0, readErr
		}
	}
}

var errNotFound = errors.New("not found")

// get reads a small document of at most limit bytes.
func (f *Feed) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	// The manifest changes with every release; a cached copy would hide it.
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := f.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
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

func (f *Feed) client() *http.Client {
	if f.Client != nil {
		return f.Client
	}
	return defaultClient
}

// defaultClient bounds connecting and waiting for an answer but not a whole
// download, which a slow connection may need minutes for; download watches
// for a stall instead.
var defaultClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
	IdleConnTimeout:       90 * time.Second,
	ForceAttemptHTTP2:     true,
}}
