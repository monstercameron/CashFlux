// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import "github.com/monstercameron/GoWebFrameWerks/h"

// OpenCombobox is a no-op outside browser builds; keyboard ArrowDown and the chevron button still open it.
//
// Temporary until GoWebFrameWidgets exposes click-to-open on kit.ComboboxOpts:
// https://github.com/monstercameron/CashFlux/issues/295
func OpenCombobox(*h.ElRef) {}
