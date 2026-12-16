package release

import (
	"crypto/ecdsa"
	"fmt"
)

// trustedKeyPEMs are the public halves of the update signing keys: the main
// key, which the release workflow signs with (secret
// TOUGEMOM_UPDATE_SIGNING_KEY), then the backup key, kept offline for the day
// the main key is lost or leaked. The private halves never enter the
// repository; see RELEASING.md. Without a key the client does not look for
// updates.
var trustedKeyPEMs = []string{
	// Main key, made 2026-12-09.
	`-----BEGIN PUBLIC KEY-----
MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE131fqS7UqNITrx13J8GTstp/x3pV
rp18c/3nEode7FGoy4SPtMKKo1yuqpHEfRoInGxrcoeuf9/643DBfRO6bQ==
-----END PUBLIC KEY-----
`,
	// Backup key, made 2026-12-09.
	`-----BEGIN PUBLIC KEY-----
MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAETZmPA4N0kxsEkuT1e9l0QR85cTJw
dFFjysOPp3l6vz+74D5Lk8zCVoUrd+E8VRHRFj8pZeRQc5EB8hcFDQz3Rg==
-----END PUBLIC KEY-----
`,
}

var trustedKeys = mustParseKeys(trustedKeyPEMs)

// TrustedKeys returns the keys a manifest's signature is checked with: by the
// client before it updates, by the release workflow before it publishes and
// by the website before it offers the downloads.
func TrustedKeys() []*ecdsa.PublicKey { return append([]*ecdsa.PublicKey(nil), trustedKeys...) }

func mustParseKeys(pems []string) []*ecdsa.PublicKey {
	keys := make([]*ecdsa.PublicKey, 0, len(pems))
	for i, p := range pems {
		key, err := ParsePublicKeyPEM([]byte(p))
		if err != nil {
			panic(fmt.Sprintf("trusted update key %d: %v", i, err))
		}
		keys = append(keys, key)
	}
	return keys
}
