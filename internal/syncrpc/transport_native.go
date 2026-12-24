// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package syncrpc

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

func (c *Client) prepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.baseURL != "" {
		ctx = rpc.WithBaseURL(ctx, c.baseURL)
	}
	if c.httpClient != nil {
		ctx = rpc.WithHTTPClient(ctx, c.httpClient)
	}
	return rpc.WithClient(ctx, c.rpcClient)
}
