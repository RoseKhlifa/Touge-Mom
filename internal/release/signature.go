package release

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
)

// ErrBadSignature means no trusted key verified the manifest.
var ErrBadSignature = errors.New("update manifest signature is invalid")

// ParsePublicKeyPEM reads a PKIX "PUBLIC KEY" block holding a P-256 key.
func ParsePublicKeyPEM(data []byte) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, errors.New(`expected a PEM "PUBLIC KEY" block`)
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ec, ok := key.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("public key is not ECDSA P-256")
	}
	return ec, nil
}

// ParsePrivateKeyPEM reads a PKCS #8 "PRIVATE KEY" or SEC 1 "EC PRIVATE KEY"
// block holding a P-256 key, as openssl genpkey writes it.
func ParsePrivateKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("no PEM block in the private key")
	}
	var (
		key any
		err error
	)
	switch block.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, fmt.Errorf("unsupported private key PEM type %q", block.Type)
	}
	if err != nil {
		return nil, err
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("private key is not ECDSA P-256")
	}
	return ec, nil
}

// Sign signs SHA-256 of data and returns the content of a ".sig" file: the
// base64 ASN.1 signature and a newline.
func Sign(data []byte, key *ecdsa.PrivateKey) ([]byte, error) {
	digest := sha256.Sum256(data)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		return nil, err
	}
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n"), nil
}

// Verify checks a ".sig" file against data with each trusted key in turn.
func Verify(data, signature []byte, keys []*ecdsa.PublicKey) error {
	if len(keys) == 0 {
		return errors.New("no trusted update keys")
	}
	if len(signature) > MaxSignatureBytes {
		return ErrBadSignature
	}
	sig, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(signature)))
	if err != nil || len(sig) == 0 {
		return ErrBadSignature
	}
	digest := sha256.Sum256(data)
	for _, key := range keys {
		if key != nil && ecdsa.VerifyASN1(key, digest[:], sig) {
			return nil
		}
	}
	return ErrBadSignature
}
