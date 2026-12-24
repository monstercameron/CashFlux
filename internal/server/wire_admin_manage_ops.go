// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
	"golang.org/x/crypto/bcrypt"
)

func createAdminUserOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, req AdminCreateUserRequest, now time.Time) (AdminCreateUserResponse, *adminOpError) {
	req.Username = strings.TrimSpace(req.Username)
	req.Role = strings.TrimSpace(req.Role)
	if req.Role == "" {
		req.Role = RoleMember
	}
	if req.Username == "" || req.Password == "" {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "username and password are required")
	}
	if len(req.Username) > maxUsernameLength {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, fmt.Sprintf("username must be at most %d characters", maxUsernameLength))
	}
	if len(req.Password) < minLocalPasswordLength {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, fmt.Sprintf("password must be at least %d characters", minLocalPasswordLength))
	}
	if !ValidRole(req.Role) {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "role must be one of: owner, member, viewer")
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInternal, "password hashing failed")
	}
	recoveryCode, err := generateRecoveryCode()
	if err != nil {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInternal, "recovery code generation failed")
	}
	recoveryHash, err := bcrypt.GenerateFromPassword([]byte(recoveryCode), bcrypt.DefaultCost)
	if err != nil {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInternal, "recovery code hashing failed")
	}
	user, err := store.createLocalUserBy(callerOf(cfg, admin), req.Username, string(passwordHash), string(recoveryHash), req.Role, now.UTC())
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.user.create.denied", "user", req.Username)
		return AdminCreateUserResponse{}, oe
	}
	if errors.Is(err, ErrUsernameTaken) {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "username is already registered")
	}
	if err != nil {
		return AdminCreateUserResponse{}, newAdminOpErr(ErrorReasonInternal, "account creation failed")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.create", "user", user.ID)
	return AdminCreateUserResponse{
		ID: user.ID, Username: user.Username, Role: user.Role, RecoveryCode: recoveryCode,
	}, nil
}

func updateAdminUserOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string, req AdminUpdateUserRequest) (AdminActionResponse, *adminOpError) {
	req.Username, req.Role = strings.TrimSpace(req.Username), strings.TrimSpace(req.Role)
	if req.Username == "" && req.Role == "" {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "username or role is required")
	}
	if len(req.Username) > maxUsernameLength {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, fmt.Sprintf("username must be at most %d characters", maxUsernameLength))
	}
	if req.Role != "" && !ValidRole(req.Role) {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "role must be one of: owner, member, viewer")
	}
	if target == admin.ID && req.Role != "" && req.Role != RoleOwner {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "an admin cannot demote their own account")
	}
	err := store.updateUserIdentityBy(callerOf(cfg, admin), target, req.Username, req.Role)
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.user.update.denied", "user", target)
		return AdminActionResponse{}, oe
	}
	switch {
	case errors.Is(err, ErrUsernameTaken):
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "username is already registered")
	case errors.Is(err, ErrUserNotFound):
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonNotFound, "user not found")
	case err != nil:
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "account update failed")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.update", "user", target)
	return AdminActionResponse{OK: true, Action: "update", UserID: target}, nil
}

func getAdminUserDetailOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string, now time.Time) (AdminUserDetailResponse, *adminOpError) {
	u, found, err := store.GetUserByID(target)
	if err != nil {
		return AdminUserDetailResponse{}, newAdminOpErr(ErrorReasonInternal, "user lookup failed")
	}
	if !found {
		return AdminUserDetailResponse{}, newAdminOpErr(ErrorReasonNotFound, "user not found")
	}
	resp := AdminUserDetailResponse{
		ID: u.ID, Provider: u.Provider, Email: u.Email,
		CreatedAt: u.CreatedAt.UTC().Format(time.RFC3339),
		Username:  u.Username,
		Role:      u.Role,
	}
	if suspended, err := store.IsUserSuspended(target); err == nil {
		resp.Suspended = suspended
	}
	if sub, ok, err := store.GetSubscription(target); err == nil && ok {
		resp.SubscriptionPlan = sub.Plan
		resp.SubscriptionStatus = sub.Status
		if !sub.CurrentPeriodEnd.IsZero() {
			resp.CurrentPeriodEnd = sub.CurrentPeriodEnd.UTC().Format(time.RFC3339)
		}
		if !sub.TrialEnd.IsZero() {
			resp.TrialEnd = sub.TrialEnd.UTC().Format(time.RFC3339)
		}
	}
	if ws, err := store.ListWorkspaces(target, false); err == nil {
		resp.WorkspaceCount = len(ws)
	}
	if bytes, err := store.UserBlobBytes(target); err == nil {
		resp.BlobBytes = bytes
	}
	resp.BlobBytesLimit = cfg.StorageLimitForPlan(resp.SubscriptionPlan)
	if usage, ok, err := store.GetUsage(target, now.UTC()); err == nil && ok {
		resp.UsageTodayRequests = usage.Requests
		resp.UsageTodayTokens = usage.Tokens
		resp.UsageTodayEstimatedCostNanoUSD = usage.EstimatedCostNanoUSD
		resp.UsageTodayCostIncomplete = usage.CostIncomplete
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.detail.read", "user", target)
	return resp, nil
}

func getAdminUserUsageOp(ctx context.Context, r *http.Request, store *Store, admin AuthUser, target string, days int, now time.Time) (AdminUsageHistoryResponse, *adminOpError) {
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	since := now.UTC().AddDate(0, 0, -(days - 1))
	usage, err := store.ListUserUsage(target, since)
	if err != nil {
		return AdminUsageHistoryResponse{}, newAdminOpErr(ErrorReasonInternal, "usage lookup failed")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.usage.read", "user", target)
	return AdminUsageHistoryResponse{UserID: target, Days: days, Usage: usage}, nil
}

func setAdminUserPlanOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string, req AdminSetPlanRequest, now time.Time) (AdminActionResponse, *adminOpError) {
	req.Plan = strings.TrimSpace(req.Plan)
	req.Status = strings.TrimSpace(req.Status)
	if req.Plan == "" && req.Status == "" {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "plan or status is required")
	}
	if req.Status != "" && !validSubscriptionStatus(req.Status) {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "status must be one of: active, trialing, past_due, canceled, revoked, none")
	}
	now = now.UTC()
	sub, action, err := store.setUserPlanBy(callerOf(cfg, admin), target, req.Plan, req.Status, now)
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.user.setPlan.denied", "user", target)
		return AdminActionResponse{}, oe
	}
	if err != nil {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "subscription update failed")
	}
	detail := sub.Plan + "/" + sub.Status
	if strings.EqualFold(strings.TrimSpace(sub.Status), "canceled") && subscriptionCloudActive(sub, now) {
		detail += " (access continues until " + sub.CurrentPeriodEnd.UTC().Format(time.RFC3339) + "; set revoked to end access immediately)"
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user."+action, "user", target)
	return AdminActionResponse{OK: true, Action: action, UserID: target, Detail: detail}, nil
}

func revokeAdminUserSessionsOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string, now time.Time) (AdminActionResponse, *adminOpError) {
	found, err := store.revokeRefreshSessionsBy(callerOf(cfg, admin), target, now.UTC())
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.user.revokeSessions.denied", "user", target)
		return AdminActionResponse{}, oe
	}
	if err != nil {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "revoke failed")
	}
	if !found {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonNotFound, "user not found")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.revokeSessions", "user", target)
	return AdminActionResponse{OK: true, Action: "revokeSessions", UserID: target}, nil
}

func setAdminUserSuspendedOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string, suspended bool, now time.Time) (AdminActionResponse, *adminOpError) {
	if target == admin.ID {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "an admin cannot change the suspension of their own account")
	}
	now = now.UTC()
	if err := store.setUserSuspendedBy(callerOf(cfg, admin), target, suspended, now); err != nil {
		if oe := ownerRefusalOpError(err); oe != nil {
			auditFromAdminOp(ctx, r, store, admin, "admin.user.suspend.denied", "user", target)
			return AdminActionResponse{}, oe
		}
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "suspend update failed")
	}
	action := "reinstate"
	if suspended {
		action = "suspend"
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user."+action, "user", target)
	if suspended {
		// Log the account out everywhere the moment it is blocked.
		if err := store.RevokeRefreshSessionsForUser(target, now); err != nil {
			return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "session revoke failed")
		}
	}
	return AdminActionResponse{OK: true, Action: action, UserID: target}, nil
}

func deleteAdminUserOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, target string) (AdminActionResponse, *adminOpError) {
	if target == admin.ID {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "an admin cannot delete their own account here")
	}
	existed, err := store.deleteAccountBy(callerOf(cfg, admin), target)
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.user.delete.denied", "user", target)
		return AdminActionResponse{}, oe
	}
	if err != nil {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonInternal, "delete failed")
	}
	if !existed {
		return AdminActionResponse{}, newAdminOpErr(ErrorReasonNotFound, "user not found")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.delete", "user", target)
	return AdminActionResponse{OK: true, Action: "delete", UserID: target}, nil
}

func migrationPreviewWithBlind(store *Store, req adminMigratePreviewRequest, blind bool) (MigrationPreview, error) {
	mode, ok := parseMigrationMode(req.Mode)
	if !ok {
		return blockPreview(MigrationPreview{Mode: MigrationMode(req.Mode)},
			fmt.Sprintf("%q is not a migration mode; use \"transfer\" or \"replace\"", req.Mode)), nil
	}
	switch mode {
	case MigrateReplace:
		return store.previewReplace(req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID, blind)
	case MigrateMerge:
		policy, ok := parseMergePolicy(req.Policy)
		if !ok {
			return blockPreview(MigrationPreview{Mode: MigrateMerge},
				fmt.Sprintf("%q is not a conflict policy; use \"prefer-target\" or \"prefer-source\"", req.Policy)), nil
		}
		return store.previewMerge(req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID, policy, blind)
	}
	return store.previewMigration(MigrateTransfer, req.SourceUserID, req.TargetUserID, req.WorkspaceID, blind)
}

func previewAdminMigrationOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, req adminMigratePreviewRequest) (MigrationPreview, *adminOpError) {
	return previewAdminMigration(ctx, r, cfg, store, admin, req, false)
}

func previewAdminMigration(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, req adminMigratePreviewRequest, blind bool) (MigrationPreview, *adminOpError) {
	if err := store.mayTouchAccounts(callerOf(cfg, admin), req.SourceUserID, req.TargetUserID); err != nil {
		if oe := ownerRefusalOpError(err); oe != nil {
			auditFromAdminOp(ctx, r, store, admin, "admin.migration.preview.denied", "workspace", strings.TrimSpace(req.WorkspaceID))
			return MigrationPreview{}, oe
		}
		return MigrationPreview{}, newAdminOpErr(ErrorReasonInternal, "preview failed")
	}
	preview, err := migrationPreviewWithBlind(store, req, blind)
	if err != nil {
		return MigrationPreview{}, newAdminOpErr(ErrorReasonInternal, "preview failed")
	}
	return preview, nil
}

func commitAdminMigrationOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, req adminMigrateCommitRequest, now time.Time) (MigrationResult, *datasetmerge.Report, *adminOpError) {
	mode, ok := parseMigrationMode(req.Mode)
	if !ok {
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonInvalidArgument,
			"unknown migration mode — use \"transfer\" or \"replace\"")
	}
	// The workspace the operator names in confirm must be the one being acted
	// on. For a replace or merge that is the target, since the target is what
	// gets overwritten and is therefore what can be lost.
	expected := strings.TrimSpace(req.WorkspaceID)
	if mode == MigrateReplace || mode == MigrateMerge {
		expected = strings.TrimSpace(req.TargetWorkspaceID)
	}
	if strings.TrimSpace(req.Confirm) != expected || expected == "" {
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonFailedPrecondition,
			"confirm must repeat the id of the workspace being changed")
	}
	caller := callerOf(cfg, admin)
	if err := store.mayTouchAccounts(caller, req.SourceUserID, req.TargetUserID); err != nil {
		if oe := ownerRefusalOpError(err); oe != nil {
			auditFromAdminOp(ctx, r, store, admin, "admin.migration.commit.denied", "workspace", expected)
			return MigrationResult{}, nil, oe
		}
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonInternal, "preview failed")
	}
	// Re-preview immediately before committing. The console's preview may be
	// minutes old, and the thing it described may have moved since — that is
	// exactly the window in which a second operator resolves the same case.
	preview, err := migrationPreview(store, req.adminMigratePreviewRequest)
	if err != nil {
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonInternal, "preview failed")
	}
	if preview.Blocked {
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonFailedPrecondition, preview.Reason)
	}
	now = now.UTC()
	if mode == MigrateMerge {
		return commitAdminMergeOp(ctx, r, store, admin, caller, req, expected, now)
	}
	var result MigrationResult
	if mode == MigrateReplace {
		result, err = store.replaceWorkspaceSnapshotBy(
			caller, req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID, now, true)
	} else {
		result, err = store.transferWorkspaceBy(caller, req.SourceUserID, req.TargetUserID, req.WorkspaceID, now, true)
	}
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.migration.commit.denied", "workspace", expected)
		return MigrationResult{}, nil, oe
	}
	if me := migrationRefusalOpError(err); me != nil {
		return MigrationResult{}, nil, me
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.migration."+string(mode), "workspace",
		result.WorkspaceID+" "+result.SourceUserID+"->"+result.TargetUserID)
	return result, nil, nil
}

func commitAdminMergeOp(ctx context.Context, r *http.Request, store *Store, admin AuthUser, caller accountCaller, req adminMigrateCommitRequest, expected string, now time.Time) (MigrationResult, *datasetmerge.Report, *adminOpError) {
	policy, ok := parseMergePolicy(req.Policy)
	if !ok {
		return MigrationResult{}, nil, newAdminOpErr(ErrorReasonInvalidArgument,
			"unknown conflict policy — use \"prefer-target\" or \"prefer-source\"")
	}
	result, mergeReport, mergeErr := store.mergeWorkspaceSnapshotBy(
		caller, req.SourceUserID, req.WorkspaceID, req.TargetUserID, req.TargetWorkspaceID, policy, now, true)
	if oe := ownerRefusalOpError(mergeErr); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.migration.commit.denied", "workspace", expected)
		return MigrationResult{}, nil, oe
	}
	if me := migrationRefusalOpError(mergeErr); me != nil {
		return MigrationResult{}, nil, me
	}
	// The merge's own counts go into the audit line: "merged" alone does
	// not say whether it moved two records or two thousand.
	auditFromAdminOp(ctx, r, store, admin, "admin.migration.merge", "workspace",
		fmt.Sprintf("%s %s->%s added=%d conflicts=%d policy=%s",
			result.WorkspaceID, result.SourceUserID, result.TargetUserID,
			mergeReport.TotalAdded, mergeReport.Conflicts, string(policy)))
	return result, &mergeReport, nil
}

func rollbackAdminMigrationOp(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, req adminRollbackRequest, now time.Time) (MigrationResult, *adminOpError) {
	if strings.TrimSpace(req.Confirm) != strings.TrimSpace(req.WorkspaceID) || strings.TrimSpace(req.WorkspaceID) == "" {
		return MigrationResult{}, newAdminOpErr(ErrorReasonFailedPrecondition,
			"confirm must repeat the id of the workspace being restored")
	}
	result, err := store.rollbackWorkspaceSnapshotBy(callerOf(cfg, admin), req.UserID, req.WorkspaceID, req.Version, now.UTC())
	if oe := ownerRefusalOpError(err); oe != nil {
		auditFromAdminOp(ctx, r, store, admin, "admin.migration.rollback.denied", "workspace", strings.TrimSpace(req.WorkspaceID))
		return MigrationResult{}, oe
	}
	if me := migrationRefusalOpError(err); me != nil {
		return MigrationResult{}, me
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.migration.rollback", "workspace",
		result.WorkspaceID+"@"+strconv.FormatInt(req.Version, 10))
	return result, nil
}
