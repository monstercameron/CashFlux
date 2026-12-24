// SPDX-License-Identifier: MIT

// Package adminrpc defines the shared RPC contract and client for CashFlux's
// operator (admin) console procedures over GoWebFrameWire. Both the native
// server and the WebAssembly operator console import this package directly with
// no generated code.
//
// Setup, cookie-session management (/v1/admin/setup, /v1/admin/session*), and
// the dev-only seed endpoint (/v1/admin/dev/seed) remain plain HTTP routes.
package adminrpc

import "github.com/monstercameron/GoWebFrameWerks/rpc"

// Procedure names registered on Registry and served under /_fw/rpc/<name>.
const (
	ProcGetOverview           = "cashflux.v1.AdminService.GetOverview"
	ProcListUsers             = "cashflux.v1.AdminService.ListUsers"
	ProcCreateUser            = "cashflux.v1.AdminService.CreateUser"
	ProcGetUser               = "cashflux.v1.AdminService.GetUser"
	ProcGetUserUsage          = "cashflux.v1.AdminService.GetUserUsage"
	ProcUpdateUser            = "cashflux.v1.AdminService.UpdateUser"
	ProcDeleteUser            = "cashflux.v1.AdminService.DeleteUser"
	ProcSetUserPlan           = "cashflux.v1.AdminService.SetUserPlan"
	ProcRevokeUserSessions    = "cashflux.v1.AdminService.RevokeUserSessions"
	ProcSetUserSuspended      = "cashflux.v1.AdminService.SetUserSuspended"
	ProcGetUserAccess         = "cashflux.v1.AdminService.GetUserAccess"
	ProcDeleteProvisionalUser = "cashflux.v1.AdminService.DeleteProvisionalUser"
	ProcListPendingDevices    = "cashflux.v1.AdminService.ListPendingDevices"
	ProcApprovePendingDevice  = "cashflux.v1.AdminService.ApprovePendingDevice"
	ProcRejectPendingDevice   = "cashflux.v1.AdminService.RejectPendingDevice"
	ProcAttachPendingDevice   = "cashflux.v1.AdminService.AttachPendingDevice"
	ProcReissuePendingDevice  = "cashflux.v1.AdminService.ReissuePendingDevice"
	ProcListDevices           = "cashflux.v1.AdminService.ListDevices"
	ProcGetUsage              = "cashflux.v1.AdminService.GetUsage"
	ProcListAuditEvents       = "cashflux.v1.AdminService.ListAuditEvents"
	ProcPreviewMigration      = "cashflux.v1.AdminService.PreviewMigration"
	ProcCommitMigration       = "cashflux.v1.AdminService.CommitMigration"
	ProcRollbackMigration     = "cashflux.v1.AdminService.RollbackMigration"
)

// Body, field-length, and page-size caps enforced by the contract and server.
const (
	MaxQueryBodyBytes      int64 = 4 << 10
	MaxCreateUserBodyBytes int64 = 8 << 10
	MaxUpdateBodyBytes     int64 = 4 << 10
	MaxSuspendBodyBytes    int64 = 1 << 10
	MaxMigrationBodyBytes  int64 = 8 << 10

	MaxIDBytes        = 200
	MaxQueryTextBytes = 200
	MaxPlanBytes      = 100

	DefaultUsersLimit   = 50
	MaxUsersLimit       = 200
	DefaultUsageDays    = 30
	MaxUsageDays        = 365
	DefaultDevicesLimit = 100
	MaxDevicesLimit     = 500
	DefaultAuditLimit   = 100
	MaxAuditLimit       = 500
)

// Registry holds all operator procedures bound by Wire.
var Registry = rpc.NewRegistry()

// GetOverview returns aggregate installation stats.
var GetOverview = rpc.Query[EmptyRequest, OverviewResponse](
	Registry, ProcGetOverview, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// ListUsers returns a page of accounts with optional identity search.
var ListUsers = rpc.Query[ListUsersRequest, ListUsersResponse](
	Registry, ProcListUsers, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// CreateUser creates a local username/password account and returns a one-time recovery code.
var CreateUser = rpc.Action[CreateUserRequest, CreateUserResponse](
	Registry, ProcCreateUser, rpc.WithMaxBodyBytes(MaxCreateUserBodyBytes),
)

// GetUser returns detailed metadata for one user account.
var GetUser = rpc.Query[UserIDRequest, UserDetailResponse](
	Registry, ProcGetUser, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// GetUserUsage returns daily AI proxy usage history for one user account.
var GetUserUsage = rpc.Query[GetUserUsageRequest, UserUsageResponse](
	Registry, ProcGetUserUsage, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// UpdateUser updates an account's username and/or role atomically.
var UpdateUser = rpc.Action[UpdateUserRequest, ActionResponse](
	Registry, ProcUpdateUser, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// DeleteUser hard-deletes a user account and its server-side data.
var DeleteUser = rpc.Action[UserIDRequest, ActionResponse](
	Registry, ProcDeleteUser, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// SetUserPlan sets or creates a manual subscription plan/status override.
var SetUserPlan = rpc.Action[SetUserPlanRequest, ActionResponse](
	Registry, ProcSetUserPlan, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// RevokeUserSessions invalidates all refresh sessions for one user account.
var RevokeUserSessions = rpc.Action[UserIDRequest, ActionResponse](
	Registry, ProcRevokeUserSessions, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// SetUserSuspended suspends or reinstates a user account.
var SetUserSuspended = rpc.Action[SetUserSuspendedRequest, ActionResponse](
	Registry, ProcSetUserSuspended, rpc.WithMaxBodyBytes(MaxSuspendBodyBytes),
)

// GetUserAccess returns blind workspace metadata and device lifecycle rows for an account.
var GetUserAccess = rpc.Query[UserIDRequest, AccessViewResponse](
	Registry, ProcGetUserAccess, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// DeleteProvisionalUser removes an unused provisional device account.
var DeleteProvisionalUser = rpc.Action[UserIDRequest, ProvisionalDeleteResponse](
	Registry, ProcDeleteProvisionalUser, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// ListPendingDevices returns unresolved device access requests.
var ListPendingDevices = rpc.Query[EmptyRequest, ListPendingDevicesResponse](
	Registry, ProcListPendingDevices, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// ApprovePendingDevice approves a pending request as a brand-new device account.
var ApprovePendingDevice = rpc.Action[DeviceIDRequest, PendingDeviceDecisionResponse](
	Registry, ProcApprovePendingDevice, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// RejectPendingDevice rejects a pending device access request.
var RejectPendingDevice = rpc.Action[DeviceIDRequest, PendingDeviceDecisionResponse](
	Registry, ProcRejectPendingDevice, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// AttachPendingDevice approves a pending request onto an existing account.
var AttachPendingDevice = rpc.Action[AttachDeviceRequest, PendingDeviceDecisionResponse](
	Registry, ProcAttachPendingDevice, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// ReissuePendingDevice mints a fresh pairing code for a previously approved device request.
var ReissuePendingDevice = rpc.Action[DeviceIDRequest, PendingDeviceDecisionResponse](
	Registry, ProcReissuePendingDevice, rpc.WithMaxBodyBytes(MaxUpdateBodyBytes),
)

// ListDevices returns device request lifecycle rows.
var ListDevices = rpc.Query[ListDevicesRequest, ListDevicesResponse](
	Registry, ProcListDevices, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// GetUsage returns the authenticated operator's daily usage row.
var GetUsage = rpc.Query[GetUsageRequest, UsageResponse](
	Registry, ProcGetUsage, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// ListAuditEvents returns global audit events for operators or own-actor events otherwise.
var ListAuditEvents = rpc.Query[ListAuditEventsRequest, ListAuditEventsResponse](
	Registry, ProcListAuditEvents, rpc.WithMaxBodyBytes(MaxQueryBodyBytes), rpc.WithNoDedup(),
)

// PreviewMigration computes the projected outcome of a workspace migration.
var PreviewMigration = rpc.Query[MigrationPreviewRequest, MigrationPreviewResponse](
	Registry, ProcPreviewMigration, rpc.WithMaxBodyBytes(MaxMigrationBodyBytes), rpc.WithNoDedup(),
)

// CommitMigration performs a previewed workspace migration after confirmation.
var CommitMigration = rpc.Action[MigrationCommitRequest, MigrationCommitResponse](
	Registry, ProcCommitMigration, rpc.WithMaxBodyBytes(MaxMigrationBodyBytes),
)

// RollbackMigration restores an archived snapshot version after confirmation.
var RollbackMigration = rpc.Action[MigrationRollbackRequest, MigrationRollbackResponse](
	Registry, ProcRollbackMigration, rpc.WithMaxBodyBytes(MaxMigrationBodyBytes),
)
