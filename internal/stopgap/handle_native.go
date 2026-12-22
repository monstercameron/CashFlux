// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import "github.com/monstercameron/GoWebFrameWerks/h"

// observable is the value the framework's observers accept for an element. The
// native observers take any key, so tests can use the reference itself.
func observable(el *h.ElRef) any { return el }
