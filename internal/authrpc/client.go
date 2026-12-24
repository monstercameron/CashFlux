// SPDX-License-Identifier: MIT

package authrpc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Re-exported sentinel errors from wireclient so callers only import authrpc.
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
	ErrUnsealedData       = wireclient.ErrUnsealedData
	ErrStreamLost         = wireclient.ErrStreamLost
)

// ErrWrongBytes says that a download is not the file its hash names.
var ErrWrongBytes = errors.New("authrpc: the downloaded bytes do not match their hash")

// ClientOption configures a Client.
type ClientOption func(*clientOptions)

type clientOptions struct {
	opts       []wireclient.Option
	deviceIDFn func() string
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

// WithDeviceID supplies the device id attached as X-CashFlux-Device-ID so
// RefreshToken can bind rotation to the calling device.
func WithDeviceID(fn func() string) ClientOption {
	return func(o *clientOptions) {
		o.deviceIDFn = fn
	}
}

// Client calls CashFlux's AuthService, AccountService.GetEntitlement, and
// BlobService procedures over GoWebFrameWire.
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
	if co.deviceIDFn != nil {
		co.opts = append(co.opts, wireclient.WithHeaderFunc(func() map[string]string {
			if id := strings.TrimSpace(co.deviceIDFn()); id != "" {
				return map[string]string{DeviceIDHeader: id}
			}
			return nil
		}))
	}
	return &Client{
		base: wireclient.NewBase("authrpc", baseURL, tokenFn, co.opts...),
	}
}

// Enroll calls AuthService.Enroll.
func (c *Client) Enroll(ctx context.Context, req backendrpc.EnrollRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := Enroll.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RedeemPairingCode calls AuthService.RedeemPairingCode.
func (c *Client) RedeemPairingCode(ctx context.Context, req backendrpc.RedeemPairingCodeRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RedeemPairingCode.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// Register calls AuthService.Register.
func (c *Client) Register(ctx context.Context, req backendrpc.RegisterRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := Register.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// Login calls AuthService.Login.
func (c *Client) Login(ctx context.Context, req backendrpc.LoginRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := Login.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ResetPassword calls AuthService.ResetPassword.
func (c *Client) ResetPassword(ctx context.Context, req backendrpc.ResetPasswordRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ResetPassword.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RefreshToken calls AuthService.RefreshToken, sending X-CashFlux-Device-ID
// when configured via WithDeviceID.
func (c *Client) RefreshToken(ctx context.Context, req backendrpc.RefreshTokenRequest) (backendrpc.TokenPairResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RefreshToken.Call(ctx, req)
	if err != nil {
		return backendrpc.TokenPairResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// Logout calls AuthService.Logout.
func (c *Client) Logout(ctx context.Context, req backendrpc.LogoutRequest) (backendrpc.LogoutResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := Logout.Call(ctx, req)
	if err != nil {
		return backendrpc.LogoutResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// ListDevices calls AuthService.ListDevices.
func (c *Client) ListDevices(ctx context.Context, req backendrpc.ListDevicesRequest) (backendrpc.ListDevicesResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := ListDevices.Call(ctx, req)
	if err != nil {
		return backendrpc.ListDevicesResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RevokeDevice calls AuthService.RevokeDevice.
func (c *Client) RevokeDevice(ctx context.Context, req backendrpc.RevokeDeviceRequest) (backendrpc.RevokeDeviceResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RevokeDevice.Call(ctx, req)
	if err != nil {
		return backendrpc.RevokeDeviceResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// RequestDevicePairing calls AuthService.RequestDevicePairing.
func (c *Client) RequestDevicePairing(ctx context.Context, req backendrpc.RequestDevicePairingRequest) (backendrpc.RequestDevicePairingResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := RequestDevicePairing.Call(ctx, req)
	if err != nil {
		return backendrpc.RequestDevicePairingResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// WatchPairingStatus subscribes to the one-shot WatchPairingStatus stream and
// calls heard when an event arrives. A stream that ends without one, because the
// server stops or the time is up, is ErrStreamLost: ask again.
func (c *Client) WatchPairingStatus(ctx context.Context, req backendrpc.WatchPairingStatusRequest, heard func(backendrpc.PairingStatusEvent)) error {
	answered := false
	err := wireclient.SubscribeOneAttempt(ctx, c.base, WatchPairingStatus, req, func(ev backendrpc.PairingStatusEvent) {
		answered = true
		if heard != nil {
			heard(ev)
		}
	})
	if err == nil && !answered {
		return ErrStreamLost
	}
	return err
}

// CancelDevicePairing calls AuthService.CancelDevicePairing.
func (c *Client) CancelDevicePairing(ctx context.Context, req backendrpc.CancelDevicePairingRequest) (backendrpc.CancelDevicePairingResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := CancelDevicePairing.Call(ctx, req)
	if err != nil {
		return backendrpc.CancelDevicePairingResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// SetPassword calls AuthService.SetPassword.
func (c *Client) SetPassword(ctx context.Context, req backendrpc.SetPasswordRequest) (backendrpc.SetPasswordResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := SetPassword.Call(ctx, req)
	if err != nil {
		return backendrpc.SetPasswordResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// GetEntitlement calls AccountService.GetEntitlement.
func (c *Client) GetEntitlement(ctx context.Context, req backendrpc.GetEntitlementRequest) (backendrpc.GetEntitlementResponse, error) {
	ctx = c.base.PrepareContext(ctx)
	resp, err := GetEntitlement.Call(ctx, req)
	if err != nil {
		return backendrpc.GetEntitlementResponse{}, c.base.Classify(ctx, err)
	}
	return resp, nil
}

// UploadBlob sends a sealed attachment via multipart POST to ProcUploadBlob.
// It uses net/http directly rather than rpc.UploadDef.Call because Werks
// v1.23.1's uploadTransport (both native and wasm) ignores AuthHeaderInterceptor
// and drops Authorization headers.
func (c *Client) UploadBlob(ctx context.Context, workspaceID, hash string, payload []byte) (backendrpc.UploadBlobResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(hash) == "" && len(payload) > 0 {
		sum := sha256.Sum256(payload)
		hash = hex.EncodeToString(sum[:])
	}
	body, contentType, err := encodeBlobMultipart(workspaceID, hash, payload)
	if err != nil {
		return backendrpc.UploadBlobResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.BaseURL()+"/_fw/rpc/"+ProcUploadBlob, body)
	if err != nil {
		return backendrpc.UploadBlobResponse{}, fmt.Errorf("authrpc: build upload request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	if tok := c.base.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if build := c.base.BuildVersion(); build != "" {
		req.Header.Set(rpc.HeaderFWBuild, build)
	}
	resp, err := c.base.HTTPClient().Do(req)
	if err != nil {
		return backendrpc.UploadBlobResponse{}, c.base.Classify(ctx, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return backendrpc.UploadBlobResponse{}, c.base.Classify(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return backendrpc.UploadBlobResponse{}, c.base.Classify(ctx, wireclient.ParseStatusErrorBody(resp.StatusCode, raw))
	}
	var out backendrpc.UploadBlobResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return backendrpc.UploadBlobResponse{}, fmt.Errorf("authrpc: decode upload response: %w", err)
	}
	return out, nil
}

func encodeBlobMultipart(workspaceID, hash string, payload []byte) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range map[string]string{
		UploadFieldWorkspaceID:  workspaceID,
		UploadFieldHash:         hash,
		UploadFieldDeclaredSize: strconv.Itoa(len(payload)),
	} {
		if err := mw.WriteField(k, v); err != nil {
			return nil, "", fmt.Errorf("authrpc: write multipart field %s: %w", k, err)
		}
	}
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="`+UploadBlobFileField+`"; filename="blob"`)
	hdr.Set("Content-Type", "application/octet-stream")
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return nil, "", fmt.Errorf("authrpc: create multipart file: %w", err)
	}
	if _, err := part.Write(payload); err != nil {
		return nil, "", fmt.Errorf("authrpc: write multipart file: %w", err)
	}
	if err := mw.Close(); err != nil {
		return nil, "", fmt.Errorf("authrpc: close multipart writer: %w", err)
	}
	return &buf, mw.FormDataContentType(), nil
}

// DownloadBlob streams a content-addressed attachment from ProcDownloadBlob and
// concatenates all chunks. Bytes that are not the ones asked for are
// ErrWrongBytes.
func (c *Client) DownloadBlob(ctx context.Context, req backendrpc.DownloadBlobRequest) ([]byte, error) {
	var out []byte
	err := wireclient.SubscribeOneAttempt(ctx, c.base, DownloadBlob, req, func(chunk backendrpc.DownloadBlobChunk) {
		out = append(out, chunk.Data...)
	})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(out)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(req.Hash)) {
		return nil, ErrWrongBytes
	}
	return out, nil
}
