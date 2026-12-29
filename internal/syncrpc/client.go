// SPDX-License-Identifier: MIT

package syncrpc

import (
	"context"
	"net/http"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/wireclient"
)

// Compile-time check that Client satisfies syncengine.Transport.
var _ syncengine.Transport = (*Client)(nil)

// ClientOption configures a Client.
type ClientOption func(*clientOptions)

type clientOptions struct {
	opts []wireclient.Option
}

// WithHTTPClient sets the *http.Client used for outbound requests.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithHTTPClient(hc))
	}
}

// WithBuildVersion sets the X-FW-Build header sent on outgoing RPC requests.
func WithBuildVersion(build string) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithBuildVersion(build))
	}
}

// Client implements syncengine.Transport over the shared Werks RPC contract.
type Client struct {
	base *wireclient.Base
}

// NewClient returns a Client targeting baseURL and attaching the bearer token
// returned by tokenFn on each request. An empty baseURL uses same-origin
// requests on js/wasm.
func NewClient(baseURL string, tokenFn func() string, opts ...ClientOption) *Client {
	co := clientOptions{
		opts: []wireclient.Option{wireclient.WithOfflineError(ErrOffline)},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&co)
		}
	}
	return &Client{
		base: wireclient.NewBase("syncrpc", baseURL, tokenFn, co.opts...),
	}
}

// AppendChanges sends a sealed change batch to the server.
func (c *Client) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AppendChanges.Call(ctx, req)
	if err != nil {
		return backendrpc.AppendChangesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListChanges fetches a page of sealed changes after req.Since.
func (c *Client) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListChanges.Call(ctx, req)
	if err != nil {
		return backendrpc.ListChangesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// PutSnapshot uploads a sealed workspace snapshot covering req.CoversSeq.
func (c *Client) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := PutSnapshot.Call(ctx, req)
	if err != nil {
		return backendrpc.PutSnapshotResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetSnapshot retrieves the newest sealed workspace snapshot if one exists.
func (c *Client) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetSnapshot.Call(ctx, req)
	if err != nil {
		return backendrpc.GetSnapshotResponse{}, c.base.Classify(ctx, err)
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
	return wireclient.SubscribeOneAttempt(ctx, c.base, Watch, req, heard)
}

// GetKeyring fetches the workspace's v2 keyring blob if present.
func (c *Client) GetKeyring(ctx context.Context, req backendrpc.GetKeyringRequest) (backendrpc.GetKeyringResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetKeyring.Call(ctx, req)
	if err != nil {
		return backendrpc.GetKeyringResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// PutKeyring conditionally replaces the workspace's v2 keyring blob using its
// expected version (compare-and-swap).
func (c *Client) PutKeyring(ctx context.Context, req backendrpc.PutKeyringRequest) (backendrpc.PutKeyringResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := PutKeyring.Call(ctx, req)
	if err != nil {
		return backendrpc.PutKeyringResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// DeleteWorkspace tombstones a workspace log so subsequent appends are refused.
func (c *Client) DeleteWorkspace(ctx context.Context, req backendrpc.BlobSyncDeleteWorkspaceRequest) (backendrpc.BlobSyncDeleteWorkspaceResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := DeleteWorkspace.Call(ctx, req)
	if err != nil {
		return backendrpc.BlobSyncDeleteWorkspaceResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// CreatePairing stores a sealed pairing envelope with a bounded lifetime.
func (c *Client) CreatePairing(ctx context.Context, req backendrpc.CreatePairingRequest) (backendrpc.CreatePairingResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := CreatePairing.Call(ctx, req)
	if err != nil {
		return backendrpc.CreatePairingResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ClaimPairing consumes a pairing envelope belonging to the authenticated account.
func (c *Client) ClaimPairing(ctx context.Context, req backendrpc.ClaimPairingRequest) (backendrpc.ClaimPairingResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ClaimPairing.Call(ctx, req)
	if err != nil {
		return backendrpc.ClaimPairingResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListWorkspaces lists the caller's workspaces with sealed labels.
func (c *Client) ListWorkspaces(ctx context.Context, req backendrpc.ListSealedWorkspacesRequest) (backendrpc.ListSealedWorkspacesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListWorkspaces.Call(ctx, req)
	if err != nil {
		return backendrpc.ListSealedWorkspacesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// PutWorkspace creates or updates a workspace using a sealed label envelope.
func (c *Client) PutWorkspace(ctx context.Context, req backendrpc.PutSealedWorkspaceRequest) (backendrpc.PutSealedWorkspaceResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := PutWorkspace.Call(ctx, req)
	if err != nil {
		return backendrpc.PutSealedWorkspaceResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ResealWorkspace replaces everything of a workspace with the same sealed with another passcode.
func (c *Client) ResealWorkspace(ctx context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ResealWorkspace.Call(ctx, req)
	if err != nil {
		return backendrpc.ResealWorkspaceResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}
