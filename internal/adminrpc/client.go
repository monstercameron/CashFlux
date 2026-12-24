// SPDX-License-Identifier: MIT

package adminrpc

import (
	"context"
	"net/http"

	"github.com/monstercameron/CashFlux/internal/wireclient"
)

// Re-exported sentinel errors from wireclient so callers only import adminrpc.
var (
	ErrUnauthenticated    = wireclient.ErrUnauthenticated
	ErrForbidden          = wireclient.ErrForbidden
	ErrNotFound           = wireclient.ErrNotFound
	ErrTooLarge           = wireclient.ErrTooLarge
	ErrRateLimited        = wireclient.ErrRateLimited
	ErrPreconditionFailed = wireclient.ErrPreconditionFailed
	ErrUnavailable        = wireclient.ErrUnavailable
	ErrUnimplemented      = wireclient.ErrUnimplemented
)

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

// WithPathPrefix overrides the default "/_fw/rpc/" path prefix (for example
// "/v1/admin/rpc/" for cookie-session operator calls).
func WithPathPrefix(prefix string) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithPathPrefix(prefix))
	}
}

// WithHeaderFunc attaches extra request headers computed on each attempt.
func WithHeaderFunc(fn func() map[string]string) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithHeaderFunc(fn))
	}
}

// WithResponseHeaderFunc observes response headers on every HTTP RPC reply.
func WithResponseHeaderFunc(fn func(http.Header)) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithResponseHeaderFunc(fn))
	}
}

// WithUnauthorizedRetry runs fn once after an HTTP 401 reply and retries that
// single call if fn returns true. Network errors are never retried.
func WithUnauthorizedRetry(fn func() bool) ClientOption {
	return func(o *clientOptions) {
		o.opts = append(o.opts, wireclient.WithUnauthorizedRetry(fn))
	}
}

// Client calls CashFlux's operator (admin) procedures over GoWebFrameWire.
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
	return &Client{
		base: wireclient.NewBase("adminrpc", baseURL, tokenFn, co.opts...),
	}
}

// GetOverview calls AdminService.GetOverview.
func (c *Client) GetOverview(ctx context.Context) (OverviewResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetOverview.Call(ctx, EmptyRequest{})
	if err != nil {
		return OverviewResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListUsers calls AdminService.ListUsers.
func (c *Client) ListUsers(ctx context.Context, req ListUsersRequest) (ListUsersResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListUsers.Call(ctx, req)
	if err != nil {
		return ListUsersResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// CreateUser calls AdminService.CreateUser.
func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (CreateUserResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := CreateUser.Call(ctx, req)
	if err != nil {
		return CreateUserResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetUser calls AdminService.GetUser.
func (c *Client) GetUser(ctx context.Context, userID string) (UserDetailResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetUser.Call(ctx, UserIDRequest{UserID: userID})
	if err != nil {
		return UserDetailResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetUserUsage calls AdminService.GetUserUsage.
func (c *Client) GetUserUsage(ctx context.Context, req GetUserUsageRequest) (UserUsageResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetUserUsage.Call(ctx, req)
	if err != nil {
		return UserUsageResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// UpdateUser calls AdminService.UpdateUser.
func (c *Client) UpdateUser(ctx context.Context, req UpdateUserRequest) (ActionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := UpdateUser.Call(ctx, req)
	if err != nil {
		return ActionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// DeleteUser calls AdminService.DeleteUser.
func (c *Client) DeleteUser(ctx context.Context, userID string) (ActionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := DeleteUser.Call(ctx, UserIDRequest{UserID: userID})
	if err != nil {
		return ActionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// SetUserPlan calls AdminService.SetUserPlan.
func (c *Client) SetUserPlan(ctx context.Context, req SetUserPlanRequest) (ActionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := SetUserPlan.Call(ctx, req)
	if err != nil {
		return ActionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RevokeUserSessions calls AdminService.RevokeUserSessions.
func (c *Client) RevokeUserSessions(ctx context.Context, userID string) (ActionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RevokeUserSessions.Call(ctx, UserIDRequest{UserID: userID})
	if err != nil {
		return ActionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// SetUserSuspended calls AdminService.SetUserSuspended.
func (c *Client) SetUserSuspended(ctx context.Context, req SetUserSuspendedRequest) (ActionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := SetUserSuspended.Call(ctx, req)
	if err != nil {
		return ActionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetUserAccess calls AdminService.GetUserAccess.
func (c *Client) GetUserAccess(ctx context.Context, userID string) (AccessViewResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetUserAccess.Call(ctx, UserIDRequest{UserID: userID})
	if err != nil {
		return AccessViewResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// DeleteProvisionalUser calls AdminService.DeleteProvisionalUser.
func (c *Client) DeleteProvisionalUser(ctx context.Context, userID string) (ProvisionalDeleteResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := DeleteProvisionalUser.Call(ctx, UserIDRequest{UserID: userID})
	if err != nil {
		return ProvisionalDeleteResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListPendingDevices calls AdminService.ListPendingDevices.
func (c *Client) ListPendingDevices(ctx context.Context) (ListPendingDevicesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListPendingDevices.Call(ctx, EmptyRequest{})
	if err != nil {
		return ListPendingDevicesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ApprovePendingDevice calls AdminService.ApprovePendingDevice.
func (c *Client) ApprovePendingDevice(ctx context.Context, deviceID string) (PendingDeviceDecisionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ApprovePendingDevice.Call(ctx, DeviceIDRequest{DeviceID: deviceID})
	if err != nil {
		return PendingDeviceDecisionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RejectPendingDevice calls AdminService.RejectPendingDevice.
func (c *Client) RejectPendingDevice(ctx context.Context, deviceID string) (PendingDeviceDecisionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RejectPendingDevice.Call(ctx, DeviceIDRequest{DeviceID: deviceID})
	if err != nil {
		return PendingDeviceDecisionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// AttachPendingDevice calls AdminService.AttachPendingDevice.
func (c *Client) AttachPendingDevice(ctx context.Context, req AttachDeviceRequest) (PendingDeviceDecisionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := AttachPendingDevice.Call(ctx, req)
	if err != nil {
		return PendingDeviceDecisionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ReissuePendingDevice calls AdminService.ReissuePendingDevice.
func (c *Client) ReissuePendingDevice(ctx context.Context, deviceID string) (PendingDeviceDecisionResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ReissuePendingDevice.Call(ctx, DeviceIDRequest{DeviceID: deviceID})
	if err != nil {
		return PendingDeviceDecisionResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListDevices calls AdminService.ListDevices.
func (c *Client) ListDevices(ctx context.Context, req ListDevicesRequest) (ListDevicesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListDevices.Call(ctx, req)
	if err != nil {
		return ListDevicesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetUsage calls AdminService.GetUsage.
func (c *Client) GetUsage(ctx context.Context, day string) (UsageResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetUsage.Call(ctx, GetUsageRequest{Day: day})
	if err != nil {
		return UsageResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListAuditEvents calls AdminService.ListAuditEvents.
func (c *Client) ListAuditEvents(ctx context.Context, req ListAuditEventsRequest) (ListAuditEventsResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListAuditEvents.Call(ctx, req)
	if err != nil {
		return ListAuditEventsResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// PreviewMigration calls AdminService.PreviewMigration.
func (c *Client) PreviewMigration(ctx context.Context, req MigrationPreviewRequest) (MigrationPreviewResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := PreviewMigration.Call(ctx, req)
	if err != nil {
		return MigrationPreviewResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// CommitMigration calls AdminService.CommitMigration.
func (c *Client) CommitMigration(ctx context.Context, req MigrationCommitRequest) (MigrationCommitResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := CommitMigration.Call(ctx, req)
	if err != nil {
		return MigrationCommitResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RollbackMigration calls AdminService.RollbackMigration.
func (c *Client) RollbackMigration(ctx context.Context, req MigrationRollbackRequest) (MigrationRollbackResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RollbackMigration.Call(ctx, req)
	if err != nil {
		return MigrationRollbackResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}
