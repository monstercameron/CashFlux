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
