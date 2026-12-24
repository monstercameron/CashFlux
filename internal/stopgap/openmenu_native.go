// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import "github.com/monstercameron/GoWebFrameWerks/h"

// OpenMenuSupported reports whether OpenMenu can activate a lazily mounted menu trigger.
//
// Temporary until GoWebFrameWidgets supports lazy Menu item construction:
// https://github.com/monstercameron/CashFlux/issues/295
const OpenMenuSupported = false

// OpenMenu is a no-op outside browser builds; callers mount widgets.Menu eagerly there.
//
// Temporary until GoWebFrameWidgets supports lazy Menu item construction:
// https://github.com/monstercameron/CashFlux/issues/295
func OpenMenu(*h.ElRef, string) {}
