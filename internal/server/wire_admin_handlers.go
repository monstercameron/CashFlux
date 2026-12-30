// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
)

func wireAdminDeleteUser(cfg Config, store *Store) func(context.Context, adminrpc.UserIDRequest) (adminrpc.ActionResponse, error) {
	return func(ctx context.Context, req adminrpc.UserIDRequest) (adminrpc.ActionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.delete", "user")
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		resp, aerr := deleteAdminUserOp(ctx, nil, cfg, store, admin, target)
		if aerr != nil {
			return adminrpc.ActionResponse{}, wireAdminError(aerr)
		}
		return toAdminActionRPC(resp), nil
	}
}

func wireAdminSetUserPlan(cfg Config, store *Store) func(context.Context, adminrpc.SetUserPlanRequest) (adminrpc.ActionResponse, error) {
	return func(ctx context.Context, req adminrpc.SetUserPlanRequest) (adminrpc.ActionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.setPlan", "user")
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		if err := validateAdminText(req.Plan, adminrpc.MaxPlanBytes, "plan"); err != nil {
			return adminrpc.ActionResponse{}, err
		}
		if err := validateAdminText(req.Status, 32, "status"); err != nil {
			return adminrpc.ActionResponse{}, err
		}
		resp, aerr := setAdminUserPlanOp(ctx, nil, cfg, store, admin, target, AdminSetPlanRequest{
			Plan:   req.Plan,
			Status: req.Status,
		}, time.Now().UTC())
		if aerr != nil {
			return adminrpc.ActionResponse{}, wireAdminError(aerr)
		}
		return toAdminActionRPC(resp), nil
	}
}

func wireAdminRevokeUserSessions(cfg Config, store *Store) func(context.Context, adminrpc.UserIDRequest) (adminrpc.ActionResponse, error) {
	return func(ctx context.Context, req adminrpc.UserIDRequest) (adminrpc.ActionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.revokeSessions", "user")
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		resp, aerr := revokeAdminUserSessionsOp(ctx, nil, cfg, store, admin, target, time.Now().UTC())
		if aerr != nil {
			return adminrpc.ActionResponse{}, wireAdminError(aerr)
		}
		return toAdminActionRPC(resp), nil
	}
}

func wireAdminSetUserSuspended(cfg Config, store *Store) func(context.Context, adminrpc.SetUserSuspendedRequest) (adminrpc.ActionResponse, error) {
	return func(ctx context.Context, req adminrpc.SetUserSuspendedRequest) (adminrpc.ActionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.suspend", "user")
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ActionResponse{}, err
		}
		resp, aerr := setAdminUserSuspendedOp(ctx, nil, cfg, store, admin, target, req.Suspended, time.Now().UTC())
		if aerr != nil {
			return adminrpc.ActionResponse{}, wireAdminError(aerr)
		}
		return toAdminActionRPC(resp), nil
	}
}

func wireAdminGetUserAccess(cfg Config, store *Store) func(context.Context, adminrpc.UserIDRequest) (adminrpc.AccessViewResponse, error) {
	return func(ctx context.Context, req adminrpc.UserIDRequest) (adminrpc.AccessViewResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.access", "user")
		if err != nil {
			return adminrpc.AccessViewResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.AccessViewResponse{}, err
		}
		view, aerr := getAdminUserAccess(cfg, store, admin, target, time.Now().UTC())
		if aerr != nil {
			return adminrpc.AccessViewResponse{}, wireAdminError(aerr)
		}
		return toAdminAccessViewRPC(view), nil
	}
}

func wireAdminDeleteProvisionalUser(cfg Config, store *Store) func(context.Context, adminrpc.UserIDRequest) (adminrpc.ProvisionalDeleteResponse, error) {
	return func(ctx context.Context, req adminrpc.UserIDRequest) (adminrpc.ProvisionalDeleteResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.user.delete_provisional", "user")
		if err != nil {
			return adminrpc.ProvisionalDeleteResponse{}, err
		}
		target, err := requireAdminUserID(req.UserID)
		if err != nil {
			return adminrpc.ProvisionalDeleteResponse{}, err
		}
		resp, aerr := deleteAdminProvisionalUser(ctx, nil, cfg, store, admin, target)
		if aerr != nil {
			return adminrpc.ProvisionalDeleteResponse{}, wireAdminError(aerr)
		}
		return adminrpc.ProvisionalDeleteResponse{OK: resp.OK, UserID: resp.UserID}, nil
	}
}

func wireAdminListPendingDevices(cfg Config, store *Store) func(context.Context, adminrpc.EmptyRequest) (adminrpc.ListPendingDevicesResponse, error) {
	return func(ctx context.Context, _ adminrpc.EmptyRequest) (adminrpc.ListPendingDevicesResponse, error) {
		if _, err := authorizeAdminWire(ctx, cfg, store, "admin.access.list", "pending_devices"); err != nil {
			return adminrpc.ListPendingDevicesResponse{}, err
		}
		devices, aerr := listAdminPendingDevices(store, time.Now().UTC())
		if aerr != nil {
			return adminrpc.ListPendingDevicesResponse{}, wireAdminError(aerr)
		}
		return toAdminPendingDevicesRPC(devices), nil
	}
}

func wireAdminApprovePendingDevice(cfg Config, store *Store) func(context.Context, adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
	return func(ctx context.Context, req adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.access.approve", "pending_device")
		if err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		if err := validateAdminIDs(strings.TrimSpace(req.DeviceID)); err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		resp, aerr := approveAdminPendingDevice(ctx, nil, store, admin, req.DeviceID, time.Now().UTC())
		if aerr != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, wireAdminError(aerr)
		}
		return toAdminPendingDecisionRPC(resp), nil
	}
}

func wireAdminRejectPendingDevice(cfg Config, store *Store) func(context.Context, adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
	return func(ctx context.Context, req adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.access.reject", "pending_device")
		if err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		if err := validateAdminIDs(strings.TrimSpace(req.DeviceID)); err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		resp, aerr := rejectAdminPendingDevice(ctx, nil, store, admin, req.DeviceID)
		if aerr != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, wireAdminError(aerr)
		}
		return toAdminPendingDecisionRPC(resp), nil
	}
}

func wireAdminAttachPendingDevice(cfg Config, store *Store) func(context.Context, adminrpc.AttachDeviceRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
	return func(ctx context.Context, req adminrpc.AttachDeviceRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.access.attach", "pending_device")
		if err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		if err := validateAdminIDs(strings.TrimSpace(req.DeviceID), strings.TrimSpace(req.UserID)); err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		resp, aerr := attachAdminPendingDevice(ctx, nil, cfg, store, admin, req.DeviceID, req.UserID, time.Now().UTC())
		if aerr != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, wireAdminError(aerr)
		}
		return toAdminPendingDecisionRPC(resp), nil
	}
}

func wireAdminReissuePendingDevice(cfg Config, store *Store) func(context.Context, adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
	return func(ctx context.Context, req adminrpc.DeviceIDRequest) (adminrpc.PendingDeviceDecisionResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.access.reissue", "pending_device")
		if err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		if err := validateAdminIDs(strings.TrimSpace(req.DeviceID)); err != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, err
		}
		resp, aerr := reissueAdminPendingDevice(ctx, nil, cfg, store, admin, req.DeviceID, time.Now().UTC())
		if aerr != nil {
			return adminrpc.PendingDeviceDecisionResponse{}, wireAdminError(aerr)
		}
		return toAdminPendingDecisionRPC(resp), nil
	}
}

func wireAdminListDevices(cfg Config, store *Store) func(context.Context, adminrpc.ListDevicesRequest) (adminrpc.ListDevicesResponse, error) {
	return func(ctx context.Context, req adminrpc.ListDevicesRequest) (adminrpc.ListDevicesResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.device.list", "devices")
		if err != nil {
			return adminrpc.ListDevicesResponse{}, err
		}
		if err := validateAdminIDs(strings.TrimSpace(req.UserID)); err != nil {
			return adminrpc.ListDevicesResponse{}, err
		}
		limit := req.Limit
		if limit > adminrpc.MaxDevicesLimit {
			limit = adminrpc.MaxDevicesLimit
		}
		devices, aerr := listAdminDevices(cfg, store, admin, req.UserID, limit, time.Now().UTC())
		if aerr != nil {
			return adminrpc.ListDevicesResponse{}, wireAdminError(aerr)
		}
		return adminrpc.ListDevicesResponse{Devices: toAdminDevicesRPC(devices)}, nil
	}
}

func wireAdminPreviewMigration(cfg Config, store *Store) func(context.Context, adminrpc.MigrationPreviewRequest) (adminrpc.MigrationPreviewResponse, error) {
	return func(ctx context.Context, req adminrpc.MigrationPreviewRequest) (adminrpc.MigrationPreviewResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.migration.preview", "workspace")
		if err != nil {
			return adminrpc.MigrationPreviewResponse{}, err
		}
		if err := validateAdminIDs(req.SourceUserID, req.TargetUserID, req.WorkspaceID, req.TargetWorkspaceID); err != nil {
			return adminrpc.MigrationPreviewResponse{}, err
		}
		if err := validateAdminText(req.Mode, 32, "mode"); err != nil {
			return adminrpc.MigrationPreviewResponse{}, err
		}
		if err := validateAdminText(req.Policy, 32, "policy"); err != nil {
			return adminrpc.MigrationPreviewResponse{}, err
		}
		preview, aerr := previewAdminMigration(ctx, nil, cfg, store, admin, adminMigratePreviewRequest{
			Mode:              req.Mode,
			SourceUserID:      req.SourceUserID,
			TargetUserID:      req.TargetUserID,
			WorkspaceID:       req.WorkspaceID,
			TargetWorkspaceID: req.TargetWorkspaceID,
			Policy:            req.Policy,
		}, true)
		if aerr != nil {
			return adminrpc.MigrationPreviewResponse{}, wireAdminError(aerr)
		}
		return toAdminMigrationPreviewRPC(preview), nil
	}
}

func wireAdminCommitMigration(cfg Config, store *Store) func(context.Context, adminrpc.MigrationCommitRequest) (adminrpc.MigrationCommitResponse, error) {
	return func(ctx context.Context, req adminrpc.MigrationCommitRequest) (adminrpc.MigrationCommitResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.migration.commit", "workspace")
		if err != nil {
			return adminrpc.MigrationCommitResponse{}, err
		}
		if err := validateAdminIDs(req.SourceUserID, req.TargetUserID, req.WorkspaceID, req.TargetWorkspaceID, req.Confirm); err != nil {
			return adminrpc.MigrationCommitResponse{}, err
		}
		if err := validateAdminText(req.Mode, 32, "mode"); err != nil {
			return adminrpc.MigrationCommitResponse{}, err
		}
		if err := validateAdminText(req.Policy, 32, "policy"); err != nil {
			return adminrpc.MigrationCommitResponse{}, err
		}
		res, report, aerr := commitAdminMigrationOp(ctx, nil, cfg, store, admin, adminMigrateCommitRequest{
			adminMigratePreviewRequest: adminMigratePreviewRequest{
				Mode:              req.Mode,
				SourceUserID:      req.SourceUserID,
				TargetUserID:      req.TargetUserID,
				WorkspaceID:       req.WorkspaceID,
				TargetWorkspaceID: req.TargetWorkspaceID,
				Policy:            req.Policy,
			},
			Confirm: req.Confirm,
		}, time.Now().UTC())
		if aerr != nil {
			return adminrpc.MigrationCommitResponse{}, wireAdminError(aerr)
		}
		return adminrpc.MigrationCommitResponse{
			Mode:            string(res.Mode),
			WorkspaceID:     res.WorkspaceID,
			SourceUserID:    res.SourceUserID,
			TargetUserID:    res.TargetUserID,
			ArchivedVersion: res.ArchivedVersion,
			CommittedAt:     res.CommittedAt,
			Warnings:        res.Warnings,
			Merge:           toAdminMergeReportRPC(report),
		}, nil
	}
}

func wireAdminRollbackMigration(cfg Config, store *Store) func(context.Context, adminrpc.MigrationRollbackRequest) (adminrpc.MigrationRollbackResponse, error) {
	return func(ctx context.Context, req adminrpc.MigrationRollbackRequest) (adminrpc.MigrationRollbackResponse, error) {
		admin, err := authorizeAdminWire(ctx, cfg, store, "admin.migration.rollback", "workspace")
		if err != nil {
			return adminrpc.MigrationRollbackResponse{}, err
		}
		if err := validateAdminIDs(req.UserID, req.WorkspaceID, req.Confirm); err != nil {
			return adminrpc.MigrationRollbackResponse{}, err
		}
		res, aerr := rollbackAdminMigrationOp(ctx, nil, cfg, store, admin, adminRollbackRequest{
			UserID:      req.UserID,
			WorkspaceID: req.WorkspaceID,
			Version:     req.Version,
			Confirm:     req.Confirm,
		}, time.Now().UTC())
		if aerr != nil {
			return adminrpc.MigrationRollbackResponse{}, wireAdminError(aerr)
		}
		return adminrpc.MigrationRollbackResponse{
			Mode:            string(res.Mode),
			WorkspaceID:     res.WorkspaceID,
			SourceUserID:    res.SourceUserID,
			TargetUserID:    res.TargetUserID,
			ArchivedVersion: res.ArchivedVersion,
			CommittedAt:     res.CommittedAt,
		}, nil
	}
}
