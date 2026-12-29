// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserstore

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/atrest"
)

// ReopenSecure reads the key of the storage again after another window has changed it, which leaves this
// one with atrest.ErrKeyStateChanged for every record. When the key needs a passcode now, the storage is
// locked afterwards and waits for UnlockSecure; that is not an error. It blocks: call it from a goroutine.
func ReopenSecure() error {
	done := make(chan error, 1)
	enqueue(func() {
		mu.Lock()
		secureLocked = false
		for key := range cache {
			if atrest.Classify(key) != atrest.MayStayPlain {
				delete(cache, key)
			}
		}
		mu.Unlock()
		err := initializeSecureBounded()
		secureInitErr = err
		if errors.Is(err, atrest.ErrLocked) {
			err = nil
		}
		done <- err
	})
	return <-done
}

// AsksPasscode reports whether the storage is locked and a passcode opens it. Locked is also true when
// the storage could not be opened for another reason.
func AsksPasscode() bool {
	mu.Lock()
	defer mu.Unlock()
	return secureLocked && (secureInitErr == nil || errors.Is(secureInitErr, atrest.ErrLocked))
}

// ReopenEmptyDeviceKey re-initializes a fresh device key ONLY when the browser cleared both the
// record store and the key store while no passcode (App Lock) was set. It refuses with
// atrest.ErrKeyStateChanged if a passcode was enabled, if any key state exists on disk, or if any
// records remain in IndexedDB, so it can never bypass App Lock or overwrite existing ciphertext.
func ReopenEmptyDeviceKey() error {
	done := make(chan error, 1)
	enqueue(func() {
		if secureInitErr != nil {
			done <- secureInitErr
			return
		}
		if secureKeys == nil || secureKeyStore == nil {
			done <- atrest.ErrKeyStateChanged
			return
		}
		prev := secureKeys.State()
		if prev == nil || prev.AppLock {
			done <- atrest.ErrKeyStateChanged
			return
		}
		state, _, err := secureKeyStore.Load()
		if err != nil {
			done <- err
			return
		}
		if state != nil {
			done <- atrest.ErrKeyStateChanged
			return
		}
		keys, err := (idbRecords{}).Keys()
		if err != nil {
			done <- err
			return
		}
		if len(keys) > 0 {
			done <- atrest.ErrKeyStateChanged
			return
		}
		mu.Lock()
		secureLocked = false
		for key := range cache {
			if atrest.Classify(key) != atrest.MayStayPlain {
				delete(cache, key)
			}
		}
		mu.Unlock()
		err = initializeSecureBounded()
		secureInitErr = err
		done <- err
	})
	return <-done
}
