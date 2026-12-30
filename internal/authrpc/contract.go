// SPDX-License-Identifier: MIT

// Package authrpc defines the shared RPC contract and client for CashFlux's
// AuthService, AccountService.GetEntitlement, and BlobService file calls over
// GoWebFrameWire. Both the native server and the WebAssembly browser client
// import this package directly with no generated code.
package authrpc

import (
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Procedure names registered on Registry (or PublicStreamRegistry for
// WatchPairingStatus) and served under /_fw/rpc/<name>.
const (
	ProcEnroll               = "cashflux.v1.AuthService.Enroll"
	ProcRedeemPairingCode    = "cashflux.v1.AuthService.RedeemPairingCode"
	ProcRegister             = "cashflux.v1.AuthService.Register"
	ProcLogin                = "cashflux.v1.AuthService.Login"
	ProcResetPassword        = "cashflux.v1.AuthService.ResetPassword"
	ProcRefreshToken         = "cashflux.v1.AuthService.RefreshToken"
	ProcLogout               = "cashflux.v1.AuthService.Logout"
	ProcListDevices          = "cashflux.v1.AuthService.ListDevices"
	ProcRevokeDevice         = "cashflux.v1.AuthService.RevokeDevice"
	ProcRequestDevicePairing = "cashflux.v1.AuthService.RequestDevicePairing"
	ProcWatchPairingStatus   = "cashflux.v1.AuthService.WatchPairingStatus"
	ProcCancelDevicePairing  = "cashflux.v1.AuthService.CancelDevicePairing"
	ProcSetPassword          = "cashflux.v1.AuthService.SetPassword"

	ProcGetEntitlement = "cashflux.v1.AccountService.GetEntitlement"

	ProcUploadBlob   = "cashflux.v1.BlobService.UploadBlob"
	ProcDownloadBlob = "cashflux.v1.BlobService.DownloadBlob"
)

// CodePasswordTooLong is the error code for a new password with more bytes than the server looks at.
const CodePasswordTooLong = "password_too_long"

// CodeUnsealedData is returned when UploadBlob receives bytes that are not a
// canonical sealed cryptobox envelope.
const CodeUnsealedData = wireclient.CodeUnsealedData

// DeviceIDHeader binds RefreshToken rotation to the calling device, matching
// the gRPC x-cashflux-device-id metadata key.
const DeviceIDHeader = "X-CashFlux-Device-ID"

// Body and payload limits. Sign-in and account calls keep small fixed bounds;
// UploadBlob matches the default server BlobMaxBytes (32 MiB) plus multipart
// framing overhead.
const (
	MaxAuthBodyBytes         int64 = 4 << 10
	MaxAuthTokenBodyBytes    int64 = 8 << 10
	MaxEntitlementBodyBytes  int64 = 4 << 10
	MaxDownloadBlobBodyBytes int64 = 4 << 10
	MaxBlobBytes             int64 = 32 << 20
	uploadMultipartOverhead  int64 = 64 << 10
	MaxUploadBlobBodyBytes   int64 = MaxBlobBytes + uploadMultipartOverhead
	MaxUploadBlobMemoryBytes int64 = 4 << 20
	UploadBlobFileField            = "file"
	UploadFieldHash                = "hash"
	UploadFieldWorkspaceID         = "workspaceId"
	UploadFieldDeclaredSize        = "declaredSizeBytes"
)

// Registry holds the AuthService unary procedures, AccountService.GetEntitlement,
// and BlobService upload/download procedures bound by Wire.
var Registry = rpc.NewRegistry()

// PublicStreamRegistry holds WatchPairingStatus separately because
// GoWebFrameWire v0.5.0's WithStream requires a non-nil Admission and provides
// no WithPublicStream helper.
var PublicStreamRegistry = rpc.NewRegistry()

// Enroll starts a new device/account enrollment (currently unimplemented on the server).
var Enroll = rpc.Action[backendrpc.EnrollRequest, backendrpc.TokenPairResponse](
	Registry, ProcEnroll, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// RedeemPairingCode links a new device to an existing account with a single-use code.
var RedeemPairingCode = rpc.Action[backendrpc.RedeemPairingCodeRequest, backendrpc.TokenPairResponse](
	Registry, ProcRedeemPairingCode, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// Register creates a username/password account when registration is open.
var Register = rpc.Action[backendrpc.RegisterRequest, backendrpc.TokenPairResponse](
	Registry, ProcRegister, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// Login authenticates an existing username/password account.
var Login = rpc.Action[backendrpc.LoginRequest, backendrpc.TokenPairResponse](
	Registry, ProcLogin, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// ResetPassword consumes a recovery code, rotates credentials, and revokes old sessions.
var ResetPassword = rpc.Action[backendrpc.ResetPasswordRequest, backendrpc.TokenPairResponse](
	Registry, ProcResetPassword, rpc.WithMaxBodyBytes(MaxAuthTokenBodyBytes),
)

// RefreshToken rotates a refresh token for a new access/refresh pair.
var RefreshToken = rpc.Action[backendrpc.RefreshTokenRequest, backendrpc.TokenPairResponse](
	Registry, ProcRefreshToken, rpc.WithMaxBodyBytes(MaxAuthTokenBodyBytes),
)

// Logout revokes the session family for the presented refresh token.
var Logout = rpc.Action[backendrpc.LogoutRequest, backendrpc.LogoutResponse](
	Registry, ProcLogout, rpc.WithMaxBodyBytes(MaxAuthTokenBodyBytes),
)

// ListDevices lists the authenticated caller's active device sessions.
var ListDevices = rpc.Query[backendrpc.ListDevicesRequest, backendrpc.ListDevicesResponse](
	Registry, ProcListDevices, rpc.WithMaxBodyBytes(MaxAuthBodyBytes), rpc.WithNoDedup(),
)

// RevokeDevice revokes one of the caller's device session families.
var RevokeDevice = rpc.Action[backendrpc.RevokeDeviceRequest, backendrpc.RevokeDeviceResponse](
	Registry, ProcRevokeDevice, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// RequestDevicePairing creates a pending admin-approved device pairing request.
var RequestDevicePairing = rpc.Action[backendrpc.RequestDevicePairingRequest, backendrpc.RequestDevicePairingResponse](
	Registry, ProcRequestDevicePairing, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// CancelDevicePairing withdraws a pending device pairing request.
var CancelDevicePairing = rpc.Action[backendrpc.CancelDevicePairingRequest, backendrpc.CancelDevicePairingResponse](
	Registry, ProcCancelDevicePairing, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// SetPassword attaches or updates username/password credentials on the caller's account.
var SetPassword = rpc.Action[backendrpc.SetPasswordRequest, backendrpc.SetPasswordResponse](
	Registry, ProcSetPassword, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// WatchPairingStatus streams the single resolution event for a pending device request.
var WatchPairingStatus = rpc.Stream[backendrpc.WatchPairingStatusRequest, backendrpc.PairingStatusEvent](
	PublicStreamRegistry, ProcWatchPairingStatus, rpc.WithMaxBodyBytes(MaxAuthBodyBytes),
)

// GetEntitlement reports cloud entitlement status and storage quota for the caller.
var GetEntitlement = rpc.Query[backendrpc.GetEntitlementRequest, backendrpc.GetEntitlementResponse](
	Registry, ProcGetEntitlement, rpc.WithMaxBodyBytes(MaxEntitlementBodyBytes), rpc.WithNoDedup(),
)

// UploadBlob uploads a content-addressed sealed cryptobox attachment via multipart POST.
var UploadBlob = rpc.UploadProc[backendrpc.UploadBlobResponse](
	Registry,
	ProcUploadBlob,
	rpc.WithUploadField(UploadBlobFileField),
	rpc.WithMaxUploadBytes(MaxUploadBlobBodyBytes),
	rpc.WithMaxUploadMemory(MaxUploadBlobMemoryBytes),
)

// DownloadBlob streams a content-addressed attachment in fixed-size chunks.
var DownloadBlob = rpc.Stream[backendrpc.DownloadBlobRequest, backendrpc.DownloadBlobChunk](
	Registry, ProcDownloadBlob, rpc.WithMaxBodyBytes(MaxDownloadBlobBodyBytes),
)
