// SPDX-License-Identifier: MIT

package applock

// ShouldReloadOnLock reports whether locking the app may reload the page into
// its locked start. Reloading is safe only when saving finished without error
// and no open form has unsaved typing; otherwise the gate must stay over the
// page so nothing is lost silently.
func ShouldReloadOnLock(saveErr error, formDirty bool) bool {
	return saveErr == nil && !formDirty
}
