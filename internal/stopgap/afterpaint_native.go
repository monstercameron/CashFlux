// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// AfterFirstPaint schedules fn right after the current commit outside browser builds so pages
// mount immediately with placeholder state and load deferred data without blocking render.
func AfterFirstPaint(ctx context.Context, fn func()) {
	if fn == nil {
		return
	}
	rx.AfterCommit(ctx, fn)
}

// FocusByID is a no-op outside browser builds.
func FocusByID(string) {}
