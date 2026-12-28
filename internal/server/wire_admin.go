// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/identity"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

func adminRPCProcedureOptions(cfg Config, store *Store) []wire.Option {
	admit := authOnlyAdmission()
	opts := []wire.Option{}
	opts = append(opts, adminUserRPCOptions(cfg, store, admit)...)
	opts = append(opts, adminDeviceRPCOptions(cfg, store, admit)...)
	opts = append(opts, adminMigrateRPCOptions(cfg, store, admit)...)
	opts = append(opts,
		wire.WithProcedure(adminrpc.GetOverview, wireAdminGetOverview(cfg, store), admit),
		wire.WithProcedure(adminrpc.ListUsers, wireAdminListUsers(cfg, store), admit),
		wire.WithProcedure(adminrpc.GetUsage, wireAdminGetUsage(cfg, store), admit),
		wire.WithProcedure(adminrpc.ListAuditEvents, wireAdminListAuditEvents(cfg, store), admit),
	)
	return opts
}

func adminUserRPCOptions(cfg Config, store *Store, admit wire.Admission) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(adminrpc.CreateUser, wireAdminCreateUser(cfg, store), admit),
		wire.WithProcedure(adminrpc.GetUser, wireAdminGetUser(cfg, store), admit),
		wire.WithProcedure(adminrpc.GetUserUsage, wireAdminGetUserUsage(cfg, store), admit),
		wire.WithProcedure(adminrpc.UpdateUser, wireAdminUpdateUser(cfg, store), admit),
		wire.WithProcedure(adminrpc.DeleteUser, wireAdminDeleteUser(cfg, store), admit),
		wire.WithProcedure(adminrpc.SetUserPlan, wireAdminSetUserPlan(cfg, store), admit),
		wire.WithProcedure(adminrpc.RevokeUserSessions, wireAdminRevokeUserSessions(cfg, store), admit),
		wire.WithProcedure(adminrpc.SetUserSuspended, wireAdminSetUserSuspended(cfg, store), admit),
		wire.WithProcedure(adminrpc.GetUserAccess, wireAdminGetUserAccess(cfg, store), admit),
		wire.WithProcedure(adminrpc.DeleteProvisionalUser, wireAdminDeleteProvisionalUser(cfg, store), admit),
	}
}

func adminDeviceRPCOptions(cfg Config, store *Store, admit wire.Admission) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(adminrpc.ListPendingDevices, wireAdminListPendingDevices(cfg, store), admit),
		wire.WithProcedure(adminrpc.ApprovePendingDevice, wireAdminApprovePendingDevice(cfg, store), admit),
		wire.WithProcedure(adminrpc.RejectPendingDevice, wireAdminRejectPendingDevice(cfg, store), admit),
		wire.WithProcedure(adminrpc.AttachPendingDevice, wireAdminAttachPendingDevice(cfg, store), admit),
		wire.WithProcedure(adminrpc.ReissuePendingDevice, wireAdminReissuePendingDevice(cfg, store), admit),
		wire.WithProcedure(adminrpc.ListDevices, wireAdminListDevices(cfg, store), admit),
	}
}

func adminMigrateRPCOptions(cfg Config, store *Store, admit wire.Admission) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(adminrpc.PreviewMigration, wireAdminPreviewMigration(cfg, store), admit),
		wire.WithProcedure(adminrpc.CommitMigration, wireAdminCommitMigration(cfg, store), admit),
		wire.WithProcedure(adminrpc.RollbackMigration, wireAdminRollbackMigration(cfg, store), admit),
	}
}

// adminWireUser reconstructs the verified AuthUser (including Token for the
// static break-glass credential check) strictly from tokenAuthenticator's
// Principal and the Authorization header. Cookies are never read.
func adminWireUser(ctx context.Context, cfg Config) (AuthUser, error) {
	p, ok := identity.From(ctx)
	if !ok || strings.TrimSpace(p.Subject) == "" {
		return AuthUser{}, rpc.Error(http.StatusUnauthorized, "unauthenticated", "operator session is missing or invalid")
	}
	authHeader := rpc.RequestHeader(ctx, "Authorization")
	tok, hasTok := bearerTokenFromHeader(http.Header{"Authorization": []string{authHeader}})
	if !hasTok {
		return AuthUser{}, rpc.Error(http.StatusUnauthorized, "unauthenticated", "operator session is missing or invalid")
	}
	user := AuthUser{ID: p.Subject}
	// Only attach Token when it matches the authenticated principal so this
	// function can never widen what tokenAuthenticator allowed.
	if cfg.matchesStaticToken(tok) && authUserFromToken(tok).ID == p.Subject {
		user.Token = tok
	} else if claims, ok := verifySessionClaims(cfg, tok, "access", time.Now().UTC()); ok && claims.Sub == p.Subject {
		user.Token = tok
	} else {
		return AuthUser{}, rpc.Error(http.StatusUnauthorized, "unauthenticated", "operator session is missing or invalid")
	}
	return user, nil
}

// authorizeAdminWire enforces the exact same store and adminOperatorAuthorized
// checks (including denial audit logging) as adminAuthorize on legacy HTTP routes.
func authorizeAdminWire(ctx context.Context, cfg Config, store *Store, action, resource string) (AuthUser, error) {
	if store == nil {
		return AuthUser{}, rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "store is not configured")
	}
	user, err := adminWireUser(ctx, cfg)
	if err != nil {
		return AuthUser{}, err
	}
	authorized, _, authErr := adminOperatorAuthorized(user, cfg, store)
	if authErr != nil {
		return AuthUser{}, rpc.Error(http.StatusInternalServerError, "internal", "role lookup failed")
	}
	if !authorized {
		auditFromAdminOp(ctx, nil, store, user, action+".denied", "admin", resource)
		return AuthUser{}, rpc.Error(http.StatusForbidden, "permission_denied", "admin access required")
	}
	return user, nil
}

func wireAdminError(e *adminOpError) error {
	if e == nil {
		return nil
	}
	switch e.reason {
	case ErrorReasonInvalidArgument:
		return rpc.Error(http.StatusBadRequest, "invalid_argument", e.message)
	case ErrorReasonPasswordTooLong:
		return rpc.Error(http.StatusBadRequest, authrpc.CodePasswordTooLong, e.message)
	case ErrorReasonUnauthenticated:
		return rpc.Error(http.StatusUnauthorized, "unauthenticated", e.message)
	case ErrorReasonPermissionDenied:
		return rpc.Error(http.StatusForbidden, "permission_denied", e.message)
	case ErrorReasonNotFound:
		return rpc.Error(http.StatusNotFound, "not_found", e.message)
	case ErrorReasonFailedPrecondition:
		return rpc.Error(http.StatusPreconditionFailed, "failed_precondition", e.message)
	case ErrorReasonRateLimited:
		return rpc.Error(http.StatusTooManyRequests, "resource_exhausted", e.message)
	default:
		return rpc.Error(http.StatusInternalServerError, "internal", e.message)
	}
}

func validateAdminIDs(ids ...string) error {
	for _, id := range ids {
		if len(id) > adminrpc.MaxIDBytes {
			return rpc.Error(http.StatusBadRequest, "invalid_argument", "an id is too long")
		}
	}
	return nil
}

func validateAdminText(value string, maxBytes int, label string) error {
	if len(value) > maxBytes {
		return rpc.Error(http.StatusBadRequest, "invalid_argument", label+" is too long")
	}
	return nil
}

func requireAdminUserID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := validateAdminIDs(id); err != nil {
		return "", err
	}
	if id == "" {
		return "", rpc.Error(http.StatusBadRequest, "invalid_argument", "user id is required")
	}
	return id, nil
}

func wireAdminGetOverview(cfg Config, store *Store) func(context.Context, adminrpc.EmptyRequest) (adminrpc.OverviewResponse, error) {
	return func(ctx context.Context, _ adminrpc.EmptyRequest) (adminrpc.OverviewResponse, error) {
		user, err := authorizeAdminWire(ctx, cfg, store, "admin.overview", "overview")
		if err != nil {
			return adminrpc.OverviewResponse{}, err
		}
		resp, aerr := loadAdminOverview(ctx, nil, cfg, store, user, time.Now().UTC())
		if aerr != nil {
			return adminrpc.OverviewResponse{}, wireAdminError(aerr)
		}
		return toAdminOverviewRPC(resp), nil
	}
}

func wireAdminListUsers(cfg Config, store *Store) func(context.Context, adminrpc.ListUsersRequest) (adminrpc.ListUsersResponse, error) {
	return func(ctx context.Context, req adminrpc.ListUsersRequest) (adminrpc.ListUsersResponse, error) {
		user, err := authorizeAdminWire(ctx, cfg, store, "admin.users", "users")
		if err != nil {
			return adminrpc.ListUsersResponse{}, err
		}
		if err := validateAdminText(req.Query, adminrpc.MaxQueryTextBytes, "search query"); err != nil {
			return adminrpc.ListUsersResponse{}, err
		}
		resp, aerr := loadAdminUsers(ctx, nil, store, user, req.Limit, req.Offset, req.Query)
		if aerr != nil {
			return adminrpc.ListUsersResponse{}, wireAdminError(aerr)
		}
		return toAdminUsersRPC(resp), nil
	}
}

func wireAdminGetUsage(cfg Config, store *Store) func(context.Context, adminrpc.GetUsageRequest) (adminrpc.UsageResponse, error) {
	return func(ctx context.Context, req adminrpc.GetUsageRequest) (adminrpc.UsageResponse, error) {
		user, err := authorizeAdminWire(ctx, cfg, store, "admin.usage", "usage")
		if err != nil {
			return adminrpc.UsageResponse{}, err
		}
		if err := validateAdminText(req.Day, 32, "day"); err != nil {
			return adminrpc.UsageResponse{}, err
		}
		resp, aerr := loadAdminUsage(store, user.ID, req.Day, time.Now().UTC())
		if aerr != nil {
			return adminrpc.UsageResponse{}, wireAdminError(aerr)
		}
		return adminrpc.UsageResponse{
			UserID:               resp.UserID,
			Day:                  resp.Day,
			Requests:             resp.Requests,
			Tokens:               resp.Tokens,
			EstimatedCostNanoUSD: resp.EstimatedCostNanoUSD,
			CostIncomplete:       resp.CostIncomplete,
		}, nil
	}
}

func wireAdminListAuditEvents(cfg Config, store *Store) func(context.Context, adminrpc.ListAuditEventsRequest) (adminrpc.ListAuditEventsResponse, error) {
	return func(ctx context.Context, req adminrpc.ListAuditEventsRequest) (adminrpc.ListAuditEventsResponse, error) {
		if store == nil {
			return adminrpc.ListAuditEventsResponse{}, rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "store is not configured")
		}
		user, err := adminWireUser(ctx, cfg)
		if err != nil {
			return adminrpc.ListAuditEventsResponse{}, err
		}
		var (
			hasAfter bool
			afterID  int64
		)
		if req.AfterID != nil {
			hasAfter = true
			afterID = *req.AfterID
		}
		events, aerr := loadAuditEvents(cfg, store, user, adminAuthBearer, hasAfter, afterID, req.Limit)
		if aerr != nil {
			return adminrpc.ListAuditEventsResponse{}, wireAdminError(aerr)
		}
		return toAdminAuditEventsRPC(events), nil
	}
}

func wireAdminCreateUser(cfg Config, store *Store) func(context.Context, adminrpc.CreateUserRequest) (adminrpc.CreateUserResponse, error) {
	return func(ctx context.Context, req adminrpc.CreateUserRequest) (adminrpc.CreateUserResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.create", "users")
		if err != nil {
			return adminrpc.CreateUserResponse{}, err
		}
		if err := validateAdminText(req.Role, 32, "role"); err != nil {
			return adminrpc.CreateUserResponse{}, err
		}
		resp, aerr := createAdminUserOp(ctx, nil, cfg, store, admin, AdminCreateUserRequest{
			Username: req.Username,
			Password: req.Password,
			Role:     req.Role,
		}, time.Now().UTC())
		if aerr != nil {
			return adminrpc.CreateUserResponse{}, wireAdminError(aerr)
		}
		return adminrpc.CreateUserResponse{
			ID:           resp.ID,
			Username:     resp.Username,
			Role:         resp.Role,
			RecoveryCode: resp.RecoveryCode,
		}, nil
	}
}

func wireAdminGetUser(cfg Config, store *Store) func(context.Context, adminrpc.UserIDRequest) (adminrpc.UserDetailResponse, error) {
	return func(ctx context.Context, req adminrpc.UserIDRequest) (adminrpc.UserDetailResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.detail", "user")
		if err != nil {
			return adminrpc.UserDetailResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.UserDetailResponse{}, err
		}
		resp, aerr := getAdminUserDetailOp(ctx, nil, cfg, store, admin, target, time.Now().UTC())
		if aerr != nil {
			return adminrpc.UserDetailResponse{}, wireAdminError(aerr)
		}
		return toAdminUserDetailRPC(resp), nil
	}
}

func wireAdminGetUserUsage(cfg Config, store *Store) func(context.Context, adminrpc.GetUserUsageRequest) (adminrpc.UserUsageResponse, error) {
	return func(ctx context.Context, req adminrpc.GetUserUsageRequest) (adminrpc.UserUsageResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.usage", "user")
		if err != nil {
			return adminrpc.UserUsageResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.UserUsageResponse{}, err
		}
		resp, aerr := getAdminUserUsageOp(ctx, nil, store, admin, target, req.Days, time.Now().UTC())
		if aerr != nil {
			return adminrpc.UserUsageResponse{}, wireAdminError(aerr)
		}
		return toAdminUserUsageRPC(resp), nil
	}
}

func wireAdminUpdateUser(cfg Config, store *Store) func(context.Context, adminrpc.UpdateUserRequest) (adminrpc.ActionResponse, error) {
	return func(ctx context.Context, req adminrpc.UpdateUserRequest) (adminrpc.ActionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.update", "user")
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		if err := validateAdminText(req.Role, 32, "role"); err != nil {
			return adminrpc.ActionResponse{}, err
		}
		resp, aerr := updateAdminUserOp(ctx, nil, cfg, store, admin, target, AdminUpdateUserRequest{
			Username: req.Username,
			Role:     req.Role,
		})
		if aerr != nil {
			return adminrpc.ActionResponse{}, wireAdminError(aerr)
		}
		return toAdminActionRPC(resp), nil
	}
}
