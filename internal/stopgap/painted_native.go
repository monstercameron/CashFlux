// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import "context"

// Painted returns at once off the browser, where nothing is painted. See the version for the browser.
func Painted(ctx context.Context) error { return ctx.Err() }
