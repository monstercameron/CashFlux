// SPDX-License-Identifier: MIT

//go:build js && wasm

package wireclient

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// PrepareContext uses Werks's built-in relative fetch transport for same-origin
// calls (empty baseURL) when no extra dynamic headers, path prefix, response
// header hook, or 401 retry hook are configured. Otherwise it supplies
// doHTTPTransport backed by net/http because Werks v1.23.1's js/wasm transports
// hardcode relative "/_fw/rpc/<name>" URLs (rpc/transport_wasm.go:28 and
// rpc/transport_subscribe_wasm.go:50,95).
func (b *Base) PrepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if b.baseURL == "" && b.extraHeadersFn == nil && !b.usesCustomTransport() {
		return rpc.WithClient(ctx, b.rpcClient)
	}
	return rpc.WithTransport(ctx, b.doHTTPTransport)
}
