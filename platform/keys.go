package platform

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// Keys keeps the app's secrets where the system keeps secrets: the
// Keychain on a Mac, the Credential Manager on Windows, the desktop's
// keyring (the Secret Service) on Linux. The keys of the
// AI services are kept there, each under the name of its service, and
// never in the app's own files.
//
// The system hands such a secret to the programs of the same user, so it
// is as safe as the user's account, and no safer.
type Keys struct{}

// keysOf is the name the system's store files the app's secrets under.
const keysOf = "brr"

// Key returns the secret kept under a name, or "" when there is none.
func (Keys) Key(name string) (string, error) {
	secret, err := keyring.Get(keysOf, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return secret, err
}

func (Keys) SetKey(name, secret string) error { return keyring.Set(keysOf, name, secret) }

// ForgetKey removes the secret kept under a name. None is no error.
func (Keys) ForgetKey(name string) error {
	if err := keyring.Delete(keysOf, name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}
