// Package release describes a published version of the desktop client: the
// manifest the release workflow signs for it, naming each kind of
// installation's program and each installer by name, size and SHA-256, and
// the public keys that verify the signature.
//
// The manifest's exact bytes are signed with an ECDSA P-256 key the
// maintainer keeps outside the repository; a manifest counts only when one of
// the public keys built in here (keys.go) verifies its signature, and a file
// only when its digest matches the signed one. The storage and the network in
// between are not trusted. The client's updater (desktop/update), the release
// workflow's tool (desktop/cmd/update-manifest) and the website's download
// area all read manifests through this package, so they trust the same keys.
package release
