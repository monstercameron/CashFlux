// SPDX-License-Identifier: MIT

package atrest

import (
	"encoding/base64"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/keyring"
)

// PasskeyWrap returns the public credential ID and PRF salt of the active passkey wrap in state,
// if App Lock is enabled and a passkey wrap is present. Readable even while the workspace is locked.
func PasskeyWrap(state *KeyState) (credentialID, prfSalt []byte, ok bool) {
	if state == nil || !state.AppLock || state.Ring == nil {
		return nil, nil, false
	}
	cur := state.Ring.Current()
	if cur == nil {
		return nil, nil, false
	}
	for _, w := range cur.Wraps {
		if w.Kind == keyring.WrapPasskey && len(w.CredentialID) > 0 && len(w.PRFSalt) > 0 {
			return slices.Clone(w.CredentialID), slices.Clone(w.PRFSalt), true
		}
	}
	return nil, nil, false
}

// SetPasskey atomically stores a passkey PRF wrap for the current WDK alongside the passcode wrap,
// replacing any earlier passkey wrap. Requires App Lock to be enabled and unlocked.
func (s *KeyService) SetPasskey(credentialID, prfSalt, prfOutput []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return err
	}
	if !s.state.AppLock {
		return fmt.Errorf("%w: app lock must be enabled before adding a passkey", ErrInvalidKeyState)
	}
	next := s.state.Clone()
	removePasskeyWraps(next.Ring, s.key.Version())
	if err := next.Ring.AddPasskeyWrap(s.key, credentialID, prfSalt, prfOutput); err != nil {
		return err
	}
	return s.commit(next, s.device)
}

// RemovePasskey atomically deletes any passkey wrap from the current WDK.
// Succeeds without committing when no passkey wrap is present.
func (s *KeyService) RemovePasskey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ready(); err != nil {
		return err
	}
	next := s.state.Clone()
	if !removePasskeyWraps(next.Ring, s.key.Version()) {
		return nil
	}
	return s.commit(next, s.device)
}

// UnlockPasskey unwraps the WDK into memory using a WebAuthn PRF output.
// Wrong credentials or PRF outputs preserve all durable bytes and return keyring's typed unwrap errors.
func (s *KeyService) UnlockPasskey(credentialID, prfOutput []byte) error {
	return s.unlock(keyring.WrapPasskey, keyring.UnwrapSecret{CredentialID: credentialID, PRFOutput: prfOutput})
}

func removePasskeyWraps(ring *keyring.Keyring, version uint32) bool {
	if ring == nil {
		return false
	}
	cur := ring.Current()
	if cur == nil || cur.Version != version {
		return false
	}
	var ids []string
	for _, w := range cur.Wraps {
		if w.Kind != keyring.WrapPasskey {
			continue
		}
		id := w.ID
		if id == "" && len(w.CredentialID) > 0 {
			id = base64.StdEncoding.EncodeToString(w.CredentialID)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		_ = ring.RemoveWrap(version, keyring.WrapPasskey, id, false)
	}
	return len(ids) > 0
}
