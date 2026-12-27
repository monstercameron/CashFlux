// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package kernel

import "context"

func yieldChunk(ctx context.Context, _ func(context.Context) error) error { return ctx.Err() }

const chunkReadsEnabled = false
