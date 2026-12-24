// SPDX-License-Identifier: MIT

package accountrpc

import (
	"context"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
)

// Re-exported sentinel errors from wireclient so callers only import accountrpc.
var (
	ErrUnauthenticated    = wireclient.ErrUnauthenticated
	ErrForbidden          = wireclient.ErrForbidden
	ErrNotFound           = wireclient.ErrNotFound
	ErrTooLarge           = wireclient.ErrTooLarge
	ErrStorageQuota       = wireclient.ErrStorageQuota
	ErrRateLimited        = wireclient.ErrRateLimited
	ErrPreconditionFailed = wireclient.ErrPreconditionFailed
	ErrUnavailable        = wireclient.ErrUnavailable
	ErrUnimplemented      = wireclient.ErrUnimplemented
	ErrStreamLost         = wireclient.ErrStreamLost
)

// ClientOption configures a Client.
type ClientOption func(*clientOptions)

type clientOptions struct {
	opts             []wireclient.Option
	idempotencyKeyFn func() string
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

// WithIdempotencyKey supplies an Idempotency-Key header sent on billing calls.
func WithIdempotencyKey(fn func() string) ClientOption {
	return func(o *clientOptions) {
		o.idempotencyKeyFn = fn
	}
}

// Client calls CashFlux's AIService, BillingService, own-account, and pairing
// code procedures over GoWebFrameWire.
type Client struct {
	base *wireclient.Base
}

// NewClient creates a Client targeting baseURL and attaching the bearer token
// returned by tokenFn on each request. An empty baseURL uses same-origin
// requests on js/wasm.
func NewClient(baseURL string, tokenFn func() string, opts ...ClientOption) *Client {
	var co clientOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&co)
		}
	}
	if co.idempotencyKeyFn != nil {
		co.opts = append(co.opts, wireclient.WithHeaderFunc(func() map[string]string {
			if key := strings.TrimSpace(co.idempotencyKeyFn()); key != "" {
				return map[string]string{IdempotencyKeyHeader: key}
			}
			return nil
		}))
	}
	return &Client{
		base: wireclient.NewBase("accountrpc", baseURL, tokenFn, co.opts...),
	}
}

// SetKey calls AIService.SetKey.
func (c *Client) SetKey(ctx context.Context, req backendrpc.SetKeyRequest) (backendrpc.SetKeyResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AISetKey.Call(ctx, req)
	if err != nil {
		return backendrpc.SetKeyResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListModels calls AIService.ListModels.
func (c *Client) ListModels(ctx context.Context, req backendrpc.ListModelsRequest) (backendrpc.ListModelsResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AIListModels.Call(ctx, req)
	if err != nil {
		return backendrpc.ListModelsResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// Chat calls AIService.Chat.
func (c *Client) Chat(ctx context.Context, req backendrpc.ChatRequest) (backendrpc.Completion, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AIChat.Call(ctx, req)
	if err != nil {
		return backendrpc.Completion{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// Vision calls AIService.Vision.
func (c *Client) Vision(ctx context.Context, req backendrpc.VisionRequest) (backendrpc.Completion, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AIVision.Call(ctx, req)
	if err != nil {
		return backendrpc.Completion{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ChatStream subscribes to AIService.ChatStream and delivers each chunk to
// onChunk. If the stream ends without a chunk marked Done, ErrStreamLost is
// returned so a truncated reply is never treated as complete.
func (c *Client) ChatStream(ctx context.Context, req backendrpc.ChatRequest, onChunk func(backendrpc.CompletionChunk)) error {
	sawDone := false
	err := wireclient.SubscribeOneAttempt(ctx, c.base, AIChatStream, req, func(chunk backendrpc.CompletionChunk) {
		if chunk.Done {
			sawDone = true
		}
		if onChunk != nil {
			onChunk(chunk)
		}
	})
	if err != nil {
		return err
	}
	if !sawDone {
		return ErrStreamLost
	}
	return nil
}

// VisionStream subscribes to AIService.VisionStream and delivers each chunk to
// onChunk. If the stream ends without a chunk marked Done, ErrStreamLost is
// returned so a truncated reply is never treated as complete.
func (c *Client) VisionStream(ctx context.Context, req backendrpc.VisionRequest, onChunk func(backendrpc.CompletionChunk)) error {
	sawDone := false
	err := wireclient.SubscribeOneAttempt(ctx, c.base, AIVisionStream, req, func(chunk backendrpc.CompletionChunk) {
		if chunk.Done {
			sawDone = true
		}
		if onChunk != nil {
			onChunk(chunk)
		}
	})
	if err != nil {
		return err
	}
	if !sawDone {
		return ErrStreamLost
	}
	return nil
}

// CreateCheckoutSession calls BillingService.CreateCheckoutSession.
func (c *Client) CreateCheckoutSession(ctx context.Context, req backendrpc.CreateCheckoutSessionRequest) (backendrpc.CreateCheckoutSessionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := BillingCreateCheckoutSession.Call(ctx, req)
	if err != nil {
		return backendrpc.CreateCheckoutSessionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// CreatePortalSession calls BillingService.CreatePortalSession.
func (c *Client) CreatePortalSession(ctx context.Context, req backendrpc.CreatePortalSessionRequest) (backendrpc.CreatePortalSessionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := BillingCreatePortalSession.Call(ctx, req)
	if err != nil {
		return backendrpc.CreatePortalSessionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetBillingStatus calls BillingService.GetBillingStatus.
func (c *Client) GetBillingStatus(ctx context.Context, req backendrpc.GetBillingStatusRequest) (backendrpc.GetBillingStatusResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := BillingGetStatus.Call(ctx, req)
	if err != nil {
		return backendrpc.GetBillingStatusResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ExportAccount calls AccountService.ExportAccount.
func (c *Client) ExportAccount(ctx context.Context, req backendrpc.ExportAccountRequest) (backendrpc.ExportAccountResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AccountExport.Call(ctx, req)
	if err != nil {
		return backendrpc.ExportAccountResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// DeleteAccount calls AccountService.DeleteAccount.
func (c *Client) DeleteAccount(ctx context.Context, req backendrpc.DeleteOwnAccountRequest) (backendrpc.DeleteOwnAccountResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AccountDelete.Call(ctx, req)
	if err != nil {
		return backendrpc.DeleteOwnAccountResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// MintPairingCode calls AccountService.MintPairingCode.
func (c *Client) MintPairingCode(ctx context.Context, req backendrpc.MintPairingCodeRequest) (backendrpc.MintPairingCodeResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := MintPairingCode.Call(ctx, req)
	if err != nil {
		return backendrpc.MintPairingCodeResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}
