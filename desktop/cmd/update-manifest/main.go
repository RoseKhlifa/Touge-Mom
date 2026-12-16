// Command update-manifest builds, signs and checks the desktop client's
// update manifest (package educoder-cli/internal/release) for the release
// workflow:
//
//	update-manifest build --assets DIR --version X.Y.Z --pub-date TIME \
//	    --release-page URL --notes-file FILE --mirror URL [--mirror URL] \
//	    [--minimum-version X.Y.Z] [--rollout PERCENT] [--disable KIND] --out FILE
//	update-manifest sign --in FILE --out FILE.sig (--key-env NAME | --key-file FILE)
//	update-manifest verify --in FILE --sig FILE.sig
//	update-manifest compare --version X.Y.Z --manifest FILE --sig FILE.sig
//	update-manifest notes --version X.Y.Z
//
// verify checks a signature with the public keys built into the client, so a
// release is never signed with a key the clients do not trust. compare prints
// "publish" when a manifest for the version may replace the published one
// (missing, unverifiable, older, or the same version published again with
// other options) and "keep" when the published one is newer. notes prints a
// version's notes from the version history (internal/release/history.md),
// for its release tag.
package main

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"educoder-cli/internal/release"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, release.TrustedKeys()); err != nil {
		fmt.Fprintln(os.Stderr, "update-manifest:", err)
		os.Exit(1)
	}
}

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func run(args []string, out io.Writer, trusted []*ecdsa.PublicKey) error {
	if len(args) == 0 {
		return errors.New("usage: update-manifest build|sign|verify|compare|notes [flags]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "build":
		var mirrors, disabled list
		assets := flags.String("assets", "", "directory with the release files")
		version := flags.String("version", "", "release version, X.Y.Z")
		pubDate := flags.String("pub-date", "", "publication time, RFC 3339")
		page := flags.String("release-page", "", "the release's page")
		notes := flags.String("notes-file", "", "release notes in Markdown")
		minimum := flags.String("minimum-version", "", "oldest version that may keep running")
		rollout := flags.Int("rollout", -1, "percentage of installations to offer the release to")
		output := flags.String("out", "", "manifest to write")
		flags.Var(&mirrors, "mirror", "base address of the files, in order")
		flags.Var(&disabled, "disable", "kind of installation that must update by hand, or *")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		m, err := build(*assets, *version, *pubDate, *page, *notes, *minimum, *rollout, mirrors, disabled, release.History())
		if err != nil {
			return err
		}
		if len(m.History) == 0 || m.History[0].Version != m.Version {
			fmt.Fprintf(os.Stderr, "warning: internal/release/history.md does not list %s; the version history tells it by the notes\n", m.Version)
		}
		for kind, name := range release.InstallerNames {
			if _, ok := m.Installers[kind]; !ok {
				fmt.Fprintf(os.Stderr, "warning: the release lacks %s; the website will not offer it\n", fmt.Sprintf(name, *version))
			}
		}
		data, err := m.Marshal()
		if err != nil {
			return err
		}
		return os.WriteFile(*output, data, 0o644)
	case "sign":
		in := flags.String("in", "", "manifest")
		output := flags.String("out", "", "signature to write")
		keyEnv := flags.String("key-env", "", "environment variable holding the private key PEM")
		keyFile := flags.String("key-file", "", "file holding the private key PEM")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		var pemData []byte
		switch {
		case *keyEnv != "" && *keyFile == "":
			pemData = []byte(os.Getenv(*keyEnv))
		case *keyFile != "" && *keyEnv == "":
			var err error
			if pemData, err = os.ReadFile(*keyFile); err != nil {
				return err
			}
		default:
			return errors.New("sign needs exactly one of --key-env and --key-file")
		}
		key, err := release.ParsePrivateKeyPEM(pemData)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return err
		}
		if _, err := release.ParseManifest(data); err != nil {
			return err
		}
		sig, err := release.Sign(data, key)
		if err != nil {
			return err
		}
		if err := release.Verify(data, sig, []*ecdsa.PublicKey{&key.PublicKey}); err != nil {
			return err
		}
		return os.WriteFile(*output, sig, 0o644)
	case "verify":
		in := flags.String("in", "", "manifest")
		sigFile := flags.String("sig", "", "signature")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		m, err := readVerified(*in, *sigFile, trusted)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "ok: 头歌妈妈 %s, signed with a key the client trusts\n", m.Version)
		return nil
	case "notes":
		version := flags.String("version", "", "the version whose notes to print")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		for _, entry := range release.History() {
			if entry.Version == *version {
				fmt.Fprintln(out, entry.Notes)
				return nil
			}
		}
		return fmt.Errorf("internal/release/history.md does not list %q", *version)
	case "compare":
		version := flags.String("version", "", "version about to be published")
		live := flags.String("manifest", "", "the published manifest, which may be missing")
		sigFile := flags.String("sig", "", "its signature")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		next, err := release.ParseVersion(*version)
		if err != nil {
			return err
		}
		published, err := readVerified(*live, *sigFile, trusted)
		switch {
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintln(out, "publish")
		case err != nil:
			// A manifest the clients would refuse anyway is replaced.
			fmt.Fprintln(os.Stderr, "the published manifest is not valid:", err)
			fmt.Fprintln(out, "publish")
		case published.ParsedVersion().Compare(next) > 0:
			fmt.Fprintln(out, "keep")
		default:
			fmt.Fprintln(out, "publish")
		}
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// build describes the release files in dir: every kind of installation must
// have its program, and the installers present are listed for the website;
// the newest part of the version history up to the release goes with them.
func build(dir, version, pubDate, page, notesFile, minimum string, rollout int, mirrors, disabled []string, history []release.HistoryEntry) (*release.Manifest, error) {
	parsed, err := release.ParseVersion(version)
	if err != nil {
		return nil, err
	}
	notes, err := os.ReadFile(notesFile)
	if err != nil {
		return nil, err
	}
	m := &release.Manifest{
		Schema: release.SchemaVersion, Product: release.Product, Channel: release.ChannelStable,
		Version: version, PubDate: pubDate, Notes: trimNotes(string(notes)),
		ReleasePage: page, MinimumVersion: minimum, Disabled: disabled, Files: map[string]release.File{},
		History: release.ForManifest(history, parsed),
	}
	if rollout >= 0 {
		m.Rollout = &rollout
	}
	for _, mirror := range mirrors {
		if !strings.HasSuffix(mirror, "/") {
			mirror += "/"
		}
		m.Mirrors = append(m.Mirrors, mirror)
	}
	kinds := make([]string, 0, len(release.AssetNames))
	for kind := range release.AssetNames {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	var missing []string
	for _, kind := range kinds {
		name := fmt.Sprintf(release.AssetNames[kind], version)
		file, err := describe(dir, name)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, name)
			continue
		}
		if err != nil {
			return nil, err
		}
		m.Files[kind] = file
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the release lacks %s", strings.Join(missing, ", "))
	}
	for kind, pattern := range release.InstallerNames {
		file, err := describe(dir, fmt.Sprintf(pattern, version))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.Installers == nil {
			m.Installers = map[string]release.File{}
		}
		m.Installers[kind] = file
	}
	return m, m.Validate()
}

// describe names a release file by its size and SHA-256.
func describe(dir, name string) (release.File, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return release.File{}, err
	}
	sum := sha256.Sum256(data)
	return release.File{Name: name, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}, nil
}

// notesCut ends notes too long for the manifest; the release page has them all.
const notesCut = "\n\n……（完整的更新说明见发布页）"

// trimNotes keeps the notes within the manifest's limit, cut at a line.
func trimNotes(notes string) string {
	notes = strings.TrimSpace(strings.ReplaceAll(notes, "\r\n", "\n"))
	if len(notes) <= release.MaxNotesBytes {
		return notes
	}
	cut := notes[:release.MaxNotesBytes-len(notesCut)]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	} else {
		cut = strings.ToValidUTF8(cut, "") // drops a character split by the cut
	}
	return strings.TrimSpace(cut) + notesCut
}

func readVerified(manifest, signature string, trusted []*ecdsa.PublicKey) (*release.Manifest, error) {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(signature)
	if err != nil {
		return nil, err
	}
	if err := release.Verify(data, sig, trusted); err != nil {
		return nil, err
	}
	return release.ParseManifest(data)
}
