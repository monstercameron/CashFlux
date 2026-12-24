// SPDX-License-Identifier: MIT

//go:build js && wasm

package notifications

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// afterFirstPicture defers non-essential wins loading to a macrotask so the alerts paint first.
func afterFirstPicture(ctx context.Context, run func()) {
	rx.After(ctx, 16*time.Millisecond, run)
}
