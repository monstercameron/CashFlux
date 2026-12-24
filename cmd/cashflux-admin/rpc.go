// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
)

// newAdminRPCClient builds the single typed Wire client for both operator
// auth modes. With a break-glass token it calls /_fw/rpc/ with Bearer auth.
// Without a token it calls the HttpOnly cookie door /v1/admin/rpc/ with the
// CSRF header, captures refreshed CSRF tokens from response headers, and
// retries once after an HTTP 401 refresh (never after a lost connection).
func newAdminRPCClient(token string) *adminrpc.Client {
	if tok := strings.TrimSpace(token); tok != "" {
		return adminrpc.NewClient("", func() string { return tok })
	}
	return adminrpc.NewClient("", nil,
		adminrpc.WithPathPrefix("/v1/admin/rpc/"),
		adminrpc.WithHeaderFunc(func() map[string]string {
			if csrf := currentAdminCSRF(); csrf != "" {
				return map[string]string{"X-CashFlux-CSRF": csrf}
			}
			return nil
		}),
		adminrpc.WithResponseHeaderFunc(captureAdminCSRFHeader),
		adminrpc.WithUnauthorizedRetry(refreshAdminSession),
	)
}

func isAdminRPCAuthErr(err error) bool {
	return errors.Is(err, adminrpc.ErrUnauthenticated) || errors.Is(err, adminrpc.ErrForbidden)
}

func fromAdminOverviewRPC(in adminrpc.OverviewResponse) *adminOverview {
	return &adminOverview{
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
}

func fromAdminUserRowsRPC(in []adminrpc.UserRow) []adminUserRow {
	out := make([]adminUserRow, 0, len(in))
	for _, u := range in {
		out = append(out, adminUserRow{
			ID:                 u.ID,
			Provider:           u.Provider,
			Email:              u.Email,
			Username:           u.Username,
			Role:               u.Role,
			CreatedAt:          u.CreatedAt,
			SubscriptionPlan:   u.SubscriptionPlan,
			SubscriptionStatus: u.SubscriptionStatus,
			Workspaces:         u.Workspaces,
			Devices:            u.Devices,
			LastSyncAt:         u.LastSyncAt,
			PendingDevices:     u.PendingDevices,
		})
	}
	return out
}

func fromAdminAuditEventsRPC(in []adminrpc.AuditEvent) []auditEvent {
	out := make([]auditEvent, 0, len(in))
	for _, ev := range in {
		out = append(out, auditEvent{
			ID:         ev.ID,
			Timestamp:  ev.Timestamp.UTC().Format(time.RFC3339),
			ActorID:    ev.ActorID,
			Action:     ev.Action,
			TargetType: ev.TargetType,
			TargetID:   ev.TargetID,
			IP:         ev.IP,
		})
	}
	return out
}

func fromAdminUserDetailRPC(in adminrpc.UserDetailResponse) *adminUserDetail {
	return &adminUserDetail{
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
		UsageTodayRequests:             in.UsageTodayRequests,
		UsageTodayTokens:               in.UsageTodayTokens,
		UsageTodayEstimatedCostNanoUSD: in.UsageTodayEstimatedCostNanoUSD,
		UsageTodayCostIncomplete:       in.UsageTodayCostIncomplete,
		Suspended:                      in.Suspended,
	}
}

func fromAdminUsageRowsRPC(in []adminrpc.UsageRow) []adminUsageRow {
	out := make([]adminUsageRow, 0, len(in))
	for _, u := range in {
		out = append(out, adminUsageRow{
			Day:                  u.Day,
			Requests:             u.Requests,
			Tokens:               u.Tokens,
			EstimatedCostNanoUSD: u.EstimatedCostNanoUSD,
			CostIncomplete:       u.CostIncomplete,
		})
	}
	return out
}

func fromAdminPendingDevicesRPC(in []adminrpc.PendingDeviceResponse) []adminPendingDevice {
	out := make([]adminPendingDevice, 0, len(in))
	for _, d := range in {
		out = append(out, adminPendingDevice{
			DeviceID:    d.DeviceID,
			Label:       d.Label,
			RequestedAt: d.RequestedAt,
			ExpiresAt:   d.ExpiresAt,
		})
	}
	return out
}

func fromAdminPendingDecisionRPC(in adminrpc.PendingDeviceDecisionResponse) *adminPendingDecision {
	return &adminPendingDecision{
		OK:          in.OK,
		Action:      in.Action,
		DeviceID:    in.DeviceID,
		PairingCode: in.PairingCode,
	}
}

func fromAdminAccessViewRPC(in adminrpc.AccessViewResponse) *adminAccessView {
	ws := make([]adminWorkspaceRow, 0, len(in.Workspaces))
	for _, w := range in.Workspaces {
		ws = append(ws, adminWorkspaceRow{
			WorkspaceID: w.WorkspaceID,
			Deleted:     w.Deleted,
			Version:     w.Version,
			UpdatedAt:   w.UpdatedAt,
			DeviceID:    w.DeviceID,
		})
	}
	devs := make([]adminDeviceRow, 0, len(in.Devices))
	for _, d := range in.Devices {
		devs = append(devs, adminDeviceRow{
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
	return &adminAccessView{
		UserID:     in.UserID,
		Username:   in.Username,
		Email:      in.Email,
		Provider:   in.Provider,
		Role:       in.Role,
		Suspended:  in.Suspended,
		CreatedAt:  in.CreatedAt,
		Workspaces: ws,
		Devices:    devs,
		LastSyncAt: in.LastSyncAt,
	}
}

func fromAdminMergeReportRPC(in *adminrpc.MergeReport) *adminMergeReport {
	if in == nil {
		return nil
	}
	cols := make([]adminCollectionChange, 0, len(in.Collections))
	for _, c := range in.Collections {
		cols = append(cols, adminCollectionChange{
			Name:       c.Name,
			Added:      c.Added,
			Conflicts:  c.Conflicts,
			Identical:  c.Identical,
			TargetOnly: c.TargetOnly,
			Total:      c.Total,
		})
	}
	return &adminMergeReport{
		Policy:                 in.Policy,
		Collections:            cols,
		TotalAdded:             in.TotalAdded,
		Conflicts:              in.Conflicts,
		KeptFromTarget:         in.KeptFromTarget,
		UnmergeableCollections: in.UnmergeableCollections,
	}
}

func fromAdminMigrationPreviewRPC(in adminrpc.MigrationPreviewResponse) *adminMigrationPreview {
	return &adminMigrationPreview{
		Mode:              in.Mode,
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
		TargetWorkspaceID: in.TargetWorkspaceID,
		Warnings:          in.Warnings,
		Blocked:           in.Blocked,
		Reason:            in.Reason,
		Merge:             fromAdminMergeReportRPC(in.Merge),
	}
}

func fromAdminMigrationCommitRPC(in adminrpc.MigrationCommitResponse) *adminMigrationResult {
	return &adminMigrationResult{
		Mode:            in.Mode,
		WorkspaceID:     in.WorkspaceID,
		SourceUserID:    in.SourceUserID,
		TargetUserID:    in.TargetUserID,
		ArchivedVersion: in.ArchivedVersion,
		CommittedAt:     in.CommittedAt,
		Merge:           fromAdminMergeReportRPC(in.Merge),
	}
}
