// SPDX-License-Identifier: MIT

package syncrpc

import (
	"context"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Compile-time check that Client satisfies syncengine.Transport.
var _ syncengine.Transport = (*Client)(nil)

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithHTTPClient sets the *http.Client used for outbound requests.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		c.httpClient = hc
	}
}

// WithBuildVersion sets the X-FW-Build header sent on outgoing RPC requests.
func WithBuildVersion(build string) ClientOption {
	return func(c *Client) {
		c.buildVersion = strings.TrimSpace(build)
	}
}

// Client implements syncengine.Transport over the shared Werks RPC contract.
type Client struct {
	baseURL      string
	tokenFn      func() string
	httpClient   *http.Client
	buildVersion string
	rpcClient    *rpc.Client
}

// NewClient returns a Client targeting baseURL and attaching the bearer token
// returned by tokenFn on each request. An empty baseURL uses same-origin
// requests on js/wasm.
func NewClient(baseURL string, tokenFn func() string, opts ...ClientOption) *Client {
	c := &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		tokenFn: tokenFn,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	rpcOpts := []rpc.ClientOption{
		rpc.WithClientInterceptor(rpc.AuthHeaderInterceptor(func(context.Context) string {
			if c.tokenFn == nil {
				return ""
			}
			return strings.TrimSpace(c.tokenFn())
		})),
	}
	if c.buildVersion != "" {
		rpcOpts = append(rpcOpts, rpc.WithClientBuildVersion(c.buildVersion))
	}
	c.rpcClient = rpc.NewClient(rpcOpts...)
	return c
}

// AppendChanges sends a sealed change batch to the server.
func (c *Client) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := AppendChanges.Call(ctx, req)
	if err != nil {
		return backendrpc.AppendChangesResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// ListChanges fetches a page of sealed changes after req.Since.
func (c *Client) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := ListChanges.Call(ctx, req)
	if err != nil {
		return backendrpc.ListChangesResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// PutSnapshot uploads a sealed workspace snapshot covering req.CoversSeq.
func (c *Client) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := PutSnapshot.Call(ctx, req)
	if err != nil {
		return backendrpc.PutSnapshotResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// GetSnapshot retrieves the newest sealed workspace snapshot if one exists.
func (c *Client) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := GetSnapshot.Call(ctx, req)
	if err != nil {
		return backendrpc.GetSnapshotResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}
