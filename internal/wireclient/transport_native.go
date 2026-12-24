// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wireclient

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// PrepareContext attaches the base URL, HTTP client, and Werks RPC client to
// ctx for native Go calls.
func (b *Base) PrepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if b.usesCustomTransport() {
		return rpc.WithTransport(ctx, b.doHTTPTransport)
	}
	if b.baseURL != "" {
		ctx = rpc.WithBaseURL(ctx, b.baseURL)
	}
	if b.httpClient != nil {
		ctx = rpc.WithHTTPClient(ctx, b.httpClient)
	}
	return rpc.WithClient(ctx, b.rpcClient)
}
