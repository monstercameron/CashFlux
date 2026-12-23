// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserstore

import "github.com/monstercameron/CashFlux/internal/atrest"

// SetPasskeySecure durably stores a WebAuthn PRF passkey wrap alongside the passcode wrap.
func SetPasskeySecure(credentialID, prfSalt, prfOutput []byte, done func(error)) {
	keyAction(func(s *atrest.KeyService) error {
		return s.SetPasskey(credentialID, prfSalt, prfOutput)
	}, done)
}

// RemovePasskeySecure durably deletes any WebAuthn PRF passkey wrap from the keyring.
func RemovePasskeySecure(done func(error)) {
	keyAction(func(s *atrest.KeyService) error { return s.RemovePasskey() }, done)
}

// UnlockPasskeySecure unwraps the existing WDK with a WebAuthn PRF output and reloads protected records.
// It blocks; run it from a goroutine and acknowledge unlock only after it returns nil.
func UnlockPasskeySecure(credentialID, prfOutput []byte) error {
	done := make(chan error, 1)
	unlockSecure(func(s *atrest.KeyService) error {
		return s.UnlockPasskey(credentialID, prfOutput)
	}, func(err error) { done <- err })
	return <-done
}
