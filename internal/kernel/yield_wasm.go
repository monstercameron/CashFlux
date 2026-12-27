// SPDX-License-Identifier: MIT

//go:build js && wasm

package kernel

import (
	"context"
	"time"
)

// A long read works for turnEvery and then leaves the browser at least turnPause to draw and to answer
// a tap.
//
// The pause must not be 0. Go runs a timer that is due before it asks whether anything is left to do, so
// it never goes back to the browser for one, and the whole read is a single pause.
const (
	turnEvery = 30 * time.Millisecond
	turnPause = time.Millisecond
)

// nextTurn says when the browser is due for a turn. All reads share it.
var nextTurn = time.NewTimer(0)

// yieldChunk returns control to the browser event loop between chunks of a large
// cold table load so the page frame stays painted and touchable.
func yieldChunk(ctx context.Context) error {
	select {
	case <-nextTurn.C:
	default:
		return ctx.Err()
	}
	defer nextTurn.Reset(turnEvery)
	pause := time.NewTimer(turnPause)
	defer pause.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-pause.C:
		return nil
	}
}

const chunkReadsEnabled = true
