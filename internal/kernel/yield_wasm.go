// SPDX-License-Identifier: MIT

//go:build js && wasm

package kernel

import (
	"context"
	"time"
)

// yieldChunk returns control to the browser event loop between chunks of a large
// cold table load so the page frame stays painted and touchable.
func yieldChunk(ctx context.Context) error {
	t := time.NewTimer(0)
	select {
	case <-ctx.Done():
		t.Stop()
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const chunkReadsEnabled = true
