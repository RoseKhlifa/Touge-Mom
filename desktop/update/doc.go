// Package update is the desktop client's signed update feed.
//
// Each release publishes a manifest (package educoder-cli/internal/release):
// the version, its notes and, for every kind of installation, the program
// that replaces it, by name, size and SHA-256. The manifest's exact bytes are
// signed with an ECDSA P-256 key the maintainer keeps outside the repository;
// the client accepts a manifest only when one of the public keys built into
// it (internal/release/keys.go) verifies the signature, and a downloaded
// program only when its digest matches the signed one. The storage and the
// network in between are not trusted: a changed manifest fails the signature
// and a changed program fails the digest.
//
// Wails' updater (github.com/wailsapp/wails/v3/pkg/updater) does the rest:
// it streams the program to a temporary file, checks the digest this package
// supplies, swaps it in, keeps the old one until the new one runs and starts
// it again. Feed is the source it asks.
//
// The manifest lives at <base>/stable/manifest.json with its signature at
// manifest.json.sig, and the programs at <base>/releases/v<version>/; a copy
// of the manifest and every program is also attached to the GitHub release.
// cmd/update-manifest builds, signs and checks manifests for the release
// workflow.
package update
