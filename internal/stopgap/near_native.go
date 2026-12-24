// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// NearWindow is true for everything off the browser, so that tests see what a person sees who scrolls.
// See the version for the browser.
func NearWindow(context.Context, *h.ElRef, string) rx.Getter[bool] { return rx.Const(true) }
