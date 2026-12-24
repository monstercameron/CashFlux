// SPDX-License-Identifier: MIT

package syncrpc

import (
	"context"
	"fmt"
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

// Watch subscribes to workspace head-advance events and invokes heard for each
// received event. It blocks until the stream ends: with nil when the server is
// about to stop, with ErrStreamLost when the stream broke off, which is also how
// a session ends whose time is up, and otherwise with a classified error. In the
// first two cases the caller watches again from its latest cursor, with a fresh
// token. Watch opens one connection only (rpc.SingleAttempt), because the
// browser transport does not reconnect either.
func (c *Client) Watch(ctx context.Context, req backendrpc.WatchRequest, heard func(backendrpc.WatchEvent)) error {
	ctx = c.prepareContext(ctx)
	done := make(chan rpc.StreamResult, 1)
	Watch.SubscribeWith(
		ctx,
		req,
		func(ev backendrpc.WatchEvent) {
			if heard != nil {
				heard(ev)
			}
		},
		nil,
		rpc.SingleAttempt(),
		rpc.OnDone(func(res rpc.StreamResult) {
			done <- res
		}),
	)
	res := <-done
	switch res.Outcome {
	case rpc.StreamCompleted:
		return nil
	case rpc.StreamTruncated:
		if res.Err == nil {
			return ErrStreamLost
		}
		return fmt.Errorf("%w: %w", ErrStreamLost, res.Err)
	default:
		return classifyError(ctx, res.Err)
	}
}

// GetKeyring fetches the workspace's v2 keyring blob if present.
func (c *Client) GetKeyring(ctx context.Context, req backendrpc.GetKeyringRequest) (backendrpc.GetKeyringResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := GetKeyring.Call(ctx, req)
	if err != nil {
		return backendrpc.GetKeyringResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// PutKeyring conditionally replaces the workspace's v2 keyring blob using its
// expected version (compare-and-swap).
func (c *Client) PutKeyring(ctx context.Context, req backendrpc.PutKeyringRequest) (backendrpc.PutKeyringResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := PutKeyring.Call(ctx, req)
	if err != nil {
		return backendrpc.PutKeyringResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// DeleteWorkspace tombstones a workspace log so subsequent appends are refused.
func (c *Client) DeleteWorkspace(ctx context.Context, req backendrpc.BlobSyncDeleteWorkspaceRequest) (backendrpc.BlobSyncDeleteWorkspaceResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := DeleteWorkspace.Call(ctx, req)
	if err != nil {
		return backendrpc.BlobSyncDeleteWorkspaceResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// CreatePairing stores a sealed pairing envelope with a bounded lifetime.
func (c *Client) CreatePairing(ctx context.Context, req backendrpc.CreatePairingRequest) (backendrpc.CreatePairingResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := CreatePairing.Call(ctx, req)
	if err != nil {
		return backendrpc.CreatePairingResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}

// ClaimPairing consumes a pairing envelope belonging to the authenticated account.
func (c *Client) ClaimPairing(ctx context.Context, req backendrpc.ClaimPairingRequest) (backendrpc.ClaimPairingResponse, error) {
	ctx = c.prepareContext(ctx)
	resp, err := ClaimPairing.Call(ctx, req)
	if err != nil {
		return backendrpc.ClaimPairingResponse{}, classifyError(ctx, err)
	}
	return resp, nil
}
