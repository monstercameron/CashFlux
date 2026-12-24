// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package kernel

import "context"

func yieldChunk(ctx context.Context) error { return ctx.Err() }

const chunkReadsEnabled = false
