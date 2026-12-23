// SPDX-License-Identifier: MIT

package uistate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
)

// AppLockTryStore keeps wrong passcode tries across reloads.
type AppLockTryStore interface {
	Tries() string
	KeepTries(string) error
}

// AppLockTry checks whether the lock passcode is waiting after wrong tries, records a non-empty
// try before checking, and reports the remaining wait when the try is refused.
func AppLockTry(store AppLockTryStore, entered string, verify func(string) bool) (ok bool, wait time.Duration) {
	tries, now := applock.ReadTries(store.Tries()), time.Now()
	if wait := tries.Wait(now); wait > 0 {
		return false, wait
	}
	if entered != "" {
		tries = tries.After(now)
		_ = store.KeepTries(tries.String()) // when the browser refuses, a person can still go on
	}
	if !verify(entered) {
		return false, tries.Wait(now)
	}
	_ = store.KeepTries("")
	return true, 0
}
