// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package kernel

import "context"

// yieldChunk gives every turn that is offered to give, where there is one. Nothing waits for a turn here,
// but a test can count them that way.
func yieldChunk(ctx context.Context, give func(context.Context) error) error {
	if give != nil {
		if err := give(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

const chunkReadsEnabled = false
