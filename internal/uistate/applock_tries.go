// SPDX-License-Identifier: MIT

package uistate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
)

// AppLockTryStore keeps wrong passcode tries across reloads.
type AppLockTryStore = applock.TryStore

var appLockGuard applock.TryGuard

// AppLockTry delegates passcode try counting and waiting to applock.
func AppLockTry(store AppLockTryStore, entered string, verify func(string) bool) (ok bool, wait time.Duration) {
	return appLockGuard.Try(store, entered, verify)
}
