// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/CashFlux/internal/datasetmerge"
)

func toAdminOverviewRPC(in AdminOverviewResponse) adminrpc.OverviewResponse {
	out := adminrpc.OverviewResponse{
		TotalUsers:        in.TotalUsers,
		SubsActive:        in.SubsActive,
		SubsTrialing:      in.SubsTrialing,
		SubsPastDue:       in.SubsPastDue,
		SubsCanceled:      in.SubsCanceled,
		EstimatedMRRCents: in.EstimatedMRRCents,
		TotalBlobBytes:    in.TotalBlobBytes,
		TodayRequests:     in.TodayRequests,
		TodayTokens:       in.TodayTokens,
		Day:               in.Day,
	}
	if in.Income != nil {
		out.Income = &adminrpc.SubscriptionIncome{
			Cents:    in.Income.Cents,
			Currency: in.Income.Currency,
			Unpriced: in.Income.Unpriced,
		}
	}
	return out
}

func toAdminUsersRPC(in AdminUsersResponse) adminrpc.ListUsersResponse {
	users := make([]adminrpc.UserRow, 0, len(in.Users))
	for _, u := range in.Users {
		users = append(users, adminrpc.UserRow{
			ID:                 u.ID,
			Provider:           u.Provider,
			Email:              u.Email,
			CreatedAt:          u.CreatedAt,
			SubscriptionPlan:   u.SubscriptionPlan,
			SubscriptionStatus: u.SubscriptionStatus,
			Role:               u.Role,
			Username:           u.Username,
			Suspended:          u.Suspended,
			Workspaces:         u.Workspaces,
			Devices:            u.Devices,
			LastSyncAt:         u.LastSyncAt,
			PendingDevices:     u.PendingDevices,
		})
	}
	return adminrpc.ListUsersResponse{
		Users:   users,
		Limit:   in.Limit,
		Offset:  in.Offset,
		Query:   in.Query,
		HasMore: in.HasMore,
	}
}

func toAdminUserDetailRPC(in AdminUserDetailResponse) adminrpc.UserDetailResponse {
	return adminrpc.UserDetailResponse{
		ID:                             in.ID,
		Provider:                       in.Provider,
		Email:                          in.Email,
		CreatedAt:                      in.CreatedAt,
		Username:                       in.Username,
		Role:                           in.Role,
		SubscriptionPlan:               in.SubscriptionPlan,
		SubscriptionStatus:             in.SubscriptionStatus,
		CurrentPeriodEnd:               in.CurrentPeriodEnd,
		TrialEnd:                       in.TrialEnd,
		WorkspaceCount:                 in.WorkspaceCount,
		BlobBytes:                      in.BlobBytes,
		BlobBytesLimit:                 in.BlobBytesLimit,
		UsageTodayRequests:             in.UsageTodayRequests,
		UsageTodayTokens:               in.UsageTodayTokens,
		UsageTodayEstimatedCostNanoUSD: in.UsageTodayEstimatedCostNanoUSD,
		UsageTodayCostIncomplete:       in.UsageTodayCostIncomplete,
		Suspended:                      in.Suspended,
	}
}

func toAdminUserUsageRPC(in AdminUsageHistoryResponse) adminrpc.UserUsageResponse {
	rows := make([]adminrpc.UsageRow, 0, len(in.Usage))
	for _, u := range in.Usage {
		rows = append(rows, adminrpc.UsageRow{
			UserID:               u.UserID,
			Day:                  u.Day,
			Requests:             u.Requests,
			Tokens:               u.Tokens,
			EstimatedCostNanoUSD: u.EstimatedCostNanoUSD,
			CostIncomplete:       u.CostIncomplete,
		})
	}
	return adminrpc.UserUsageResponse{
		UserID: in.UserID,
		Days:   in.Days,
		Usage:  rows,
	}
}

func toAdminActionRPC(in AdminActionResponse) adminrpc.ActionResponse {
	return adminrpc.ActionResponse{
		OK:     in.OK,
		Action: in.Action,
		UserID: in.UserID,
		Detail: in.Detail,
	}
}

func toAdminPendingDevicesRPC(in []AdminPendingDeviceResponse) adminrpc.ListPendingDevicesResponse {
	out := make([]adminrpc.PendingDeviceResponse, 0, len(in))
	for _, d := range in {
		out = append(out, adminrpc.PendingDeviceResponse{
			DeviceID:    d.DeviceID,
			Label:       d.Label,
			RequestedAt: d.RequestedAt,
			ExpiresAt:   d.ExpiresAt,
		})
	}
	return adminrpc.ListPendingDevicesResponse{Devices: out}
}

func toAdminPendingDecisionRPC(in AdminPendingDeviceDecisionResponse) adminrpc.PendingDeviceDecisionResponse {
	return adminrpc.PendingDeviceDecisionResponse{
		OK:          in.OK,
		Action:      in.Action,
		DeviceID:    in.DeviceID,
		PairingCode: in.PairingCode,
	}
}

func toAdminDevicesRPC(in []AdminDeviceResponse) []adminrpc.DeviceResponse {
	out := make([]adminrpc.DeviceResponse, 0, len(in))
	for _, d := range in {
		out = append(out, adminrpc.DeviceResponse{
			DeviceID:       d.DeviceID,
			Label:          d.Label,
			Status:         d.Status,
			UserID:         d.UserID,
			RequestedAt:    d.RequestedAt,
			ExpiresAt:      d.ExpiresAt,
			ResolvedAt:     d.ResolvedAt,
			ResolvedBy:     d.ResolvedBy,
			RedeemedAt:     d.RedeemedAt,
			HasPairingCode: d.HasPairingCode,
			Reissuable:     d.Reissuable,
		})
	}
	return out
}

func toAdminAccessViewRPC(in AdminAccessView) adminrpc.AccessViewResponse {
	// Readable household names are intentionally omitted from the Wire contract.
	workspaces := make([]adminrpc.WorkspaceInfo, 0, len(in.Workspaces))
	for _, ws := range in.Workspaces {
		workspaces = append(workspaces, adminrpc.WorkspaceInfo{
			WorkspaceID: ws.WorkspaceID,
			Deleted:     ws.Deleted,
			Version:     ws.Version,
			UpdatedAt:   ws.UpdatedAt,
			DeviceID:    ws.DeviceID,
		})
	}
	return adminrpc.AccessViewResponse{
		UserID:     in.UserID,
		Username:   in.Username,
		Email:      in.Email,
		Provider:   in.Provider,
		Role:       in.Role,
		Suspended:  in.Suspended,
		CreatedAt:  in.CreatedAt,
		Workspaces: workspaces,
		Devices:    toAdminDevicesRPC(in.Devices),
		LastSyncAt: in.LastSyncAt,
	}
}

func toAdminAuditEventsRPC(in []AuditEvent) adminrpc.ListAuditEventsResponse {
	out := make([]adminrpc.AuditEvent, 0, len(in))
	for _, ev := range in {
		out = append(out, adminrpc.AuditEvent{
			ID:           ev.ID,
			Timestamp:    ev.Timestamp,
			ActorID:      ev.ActorID,
			Action:       ev.Action,
			TargetType:   ev.TargetType,
			TargetID:     ev.TargetID,
			IP:           ev.IP,
			RequestID:    ev.RequestID,
			PreviousHash: ev.PreviousHash,
			Hash:         ev.Hash,
		})
	}
	return adminrpc.ListAuditEventsResponse{Events: out}
}

func toAdminMergeReportRPC(in *datasetmerge.Report) *adminrpc.MergeReport {
	if in == nil {
		return nil
	}
	cols := make([]adminrpc.CollectionChange, 0, len(in.Collections))
	for _, c := range in.Collections {
		cols = append(cols, adminrpc.CollectionChange{
			Name:       c.Name,
			Added:      c.Added,
			Conflicts:  c.Conflicts,
			Identical:  c.Identical,
			TargetOnly: c.TargetOnly,
			Total:      c.Total,
		})
	}
	return &adminrpc.MergeReport{
		Policy:                 string(in.Policy),
		Collections:            cols,
		TotalAdded:             in.TotalAdded,
		Conflicts:              in.Conflicts,
		KeptFromTarget:         in.KeptFromTarget,
		UnmergeableCollections: in.UnmergeableCollections,
	}
}

func toAdminMigrationPreviewRPC(in MigrationPreview) adminrpc.MigrationPreviewResponse {
	return adminrpc.MigrationPreviewResponse{
		Mode:              string(in.Mode),
		SourceUserID:      in.SourceUserID,
		TargetUserID:      in.TargetUserID,
		WorkspaceID:       in.WorkspaceID,
		SourceBytes:       in.SourceBytes,
		SourceVersion:     in.SourceVersion,
		SourceUpdated:     in.SourceUpdated,
		SourceBlobs:       in.SourceBlobs,
		TargetExists:      in.TargetExists,
		TargetBytes:       in.TargetBytes,
		TargetVersion:     in.TargetVersion,
		TargetUpdated:     in.TargetUpdated,
		TargetBlobs:       in.TargetBlobs,
		TargetWorkspaceID: in.TargetWorkspac,
		Warnings:          in.Warnings,
		Blocked:           in.Blocked,
		Reason:            in.Reason,
		Merge:             toAdminMergeReportRPC(in.Merge),
	}
}
