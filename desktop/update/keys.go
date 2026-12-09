package update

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
var trustedKeyPEMs = []string{}

var trustedKeys = mustParseKeys(trustedKeyPEMs)

// TrustedKeys returns the keys a manifest's signature is checked with.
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
