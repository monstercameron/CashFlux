// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/GoWebComponents/v8/state"
)

// UseSweepConfigOpen returns the shared atom controlling whether the "Sweep
// leftovers" config flip modal is open. The budgets toolbar button sets it; the
// budgets surface renders the modal from its root (outside any tile transform)
// when it is true.
func UseSweepConfigOpen() state.Atom[bool] {
	return state.UseAtom("budgets:sweep-config-open", false)
}
