package localapp

import (
	"errors"
	"sync"

	"github.com/zalando/go-keyring"
)

// Secrets keeps the model key out of plain files.
type Secrets interface {
	// Get returns "" and no error when nothing is stored.
	Get(name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
	// Kind is "keychain" or "memory" (lost when the client quits).
	Kind() string
}

// keychainService names the entries in Windows Credential Manager and the
// macOS keychain.
const keychainService = "TougeMom"

// SystemSecrets uses the system keychain: Windows Credential Manager, the
// macOS keychain, or the Secret Service on Linux. Where none is available
// (a Linux desktop without one) the key is kept in memory only, and the
// settings page says so.
func SystemSecrets() Secrets {
	if _, err := keyring.Get(keychainService, "probe"); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return NewMemorySecrets()
	}
	return keychain{}
}

type keychain struct{}

func (keychain) Get(name string) (string, error) {
	value, err := keyring.Get(keychainService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return value, err
}

func (keychain) Set(name, value string) error { return keyring.Set(keychainService, name, value) }

func (keychain) Delete(name string) error {
	if err := keyring.Delete(keychainService, name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

func (keychain) Kind() string { return "keychain" }

// NewMemorySecrets keeps values for the life of the process.
func NewMemorySecrets() Secrets { return &memorySecrets{values: map[string]string{}} }

type memorySecrets struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memorySecrets) Get(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[name], nil
}

func (m *memorySecrets) Set(name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[name] = value
	return nil
}

func (m *memorySecrets) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, name)
	return nil
}

func (m *memorySecrets) Kind() string { return "memory" }
