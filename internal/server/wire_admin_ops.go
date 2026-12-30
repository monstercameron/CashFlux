// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// adminOpError carries a structured error reason and plain-English message that
// both the legacy HTTP handlers and the Wire procedures emit identically.
type adminOpError struct {
	reason     ErrorReason
	message    string
	clearAdmin bool
}

func newAdminOpErr(reason ErrorReason, message string) *adminOpError {
	return &adminOpError{reason: reason, message: message}
}

func (e *adminOpError) writeHTTP(w http.ResponseWriter) {
	writeErrorJSON(w, e.reason, e.message)
}

func pairingRefusalOpError(err error) *adminOpError {
	switch {
	case errors.Is(err, errNoSuchAccount):
		return newAdminOpErr(ErrorReasonNotFound, "no such account")
	case errors.Is(err, errAccountPrivileged):
		return newAdminOpErr(ErrorReasonPermissionDenied, "only the owner can pair a new device to the owner account")
	case errors.Is(err, errAccountSuspended):
		return newAdminOpErr(ErrorReasonFailedPrecondition, "account is suspended")
	default:
		return nil
	}
}

func migrationRefusalOpError(err error) *adminOpError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrMigrationSourceMissing):
		return newAdminOpErr(ErrorReasonFailedPrecondition, "the source account no longer owns that workspace")
	case errors.Is(err, ErrMigrationTargetMissing):
		return newAdminOpErr(ErrorReasonNotFound, "no such target account")
	case errors.Is(err, ErrMigrationSameAccount):
		return newAdminOpErr(ErrorReasonInvalidArgument, "source and target are the same account")
	case errors.Is(err, ErrMigrationTargetUnlocked):
		return newAdminOpErr(ErrorReasonFailedPrecondition,
			"suspend the target account first — it must be locked while its data changes hands")
	case errors.Is(err, ErrMigrationSealedUnsupported):
		return newAdminOpErr(ErrorReasonFailedPrecondition,
			"sealed workspaces cannot be replaced, merged, or rolled back on the server")
	default:
		return newAdminOpErr(ErrorReasonInternal, "migration failed")
	}
}

func auditFromAdminOp(ctx context.Context, r *http.Request, store *Store, user AuthUser, action, targetType, targetID string) {
	if r != nil {
		auditFromRequest(r, store, user, action, targetType, targetID)
		return
	}
	if store == nil || strings.TrimSpace(user.ID) == "" {
		return
	}
	requestID, _ := RequestIDFromContext(ctx)
	recordAudit(ctx, store, AuditEvent{
		Timestamp:  time.Now().UTC(),
		ActorID:    user.ID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		IP:         clientAddressFromContext(ctx),
		RequestID:  requestID,
	})
}

func loadAdminOverview(ctx context.Context, r *http.Request, cfg Config, store *Store, user AuthUser, now time.Time) (AdminOverviewResponse, *adminOpError) {
	today := now.UTC()
	stats, err := store.AdminOverview(today)
	if err != nil {
		return AdminOverviewResponse{}, newAdminOpErr(ErrorReasonInternal, "overview lookup failed")
	}
	income, err := store.SubscriptionIncome(cfg)
	if err != nil {
		return AdminOverviewResponse{}, newAdminOpErr(ErrorReasonInternal, "income lookup failed")
	}
	auditFromAdminOp(ctx, r, store, user, "admin.overview.read", "admin", "overview")
	response := AdminOverviewResponse{
		TotalUsers:        stats.TotalUsers,
		SubsActive:        stats.SubsActive,
		SubsTrialing:      stats.SubsTrialing,
		SubsPastDue:       stats.SubsPastDue,
		SubsCanceled:      stats.SubsCanceled,
		EstimatedMRRCents: income.Cents,
		TotalBlobBytes:    stats.TotalBlobBytes,
		TodayRequests:     stats.TodayRequests,
		TodayTokens:       stats.TodayTokens,
		Day:               today.Format("2006-01-02"),
	}
	if cfg.Billing {
		response.Income = &income
	}
	return response, nil
}

func loadAdminUsers(ctx context.Context, r *http.Request, store *Store, user AuthUser, limit, offset int, query string) (AdminUsersResponse, *adminOpError) {
	if offset < 0 {
		offset = 0
	}
	// Cap and floor enforced inside ListUsers; mirror them here for the response.
	if limit > 200 {
		limit = 200
	}
	if limit <= 0 {
		limit = 50
	}
	query = strings.TrimSpace(query)
	// Fetch one extra row to know whether a next page exists, without a COUNT.
	users, err := store.ListUsersFiltered(limit+1, offset, query)
	if err != nil {
		return AdminUsersResponse{}, newAdminOpErr(ErrorReasonInternal, "users lookup failed")
	}
	hasMore := len(users) > limit
	if hasMore {
		users = users[:limit]
	}
	auditFromAdminOp(ctx, r, store, user, "admin.users.read", "admin", "users")
	return AdminUsersResponse{
		Users:   users,
		Limit:   limit,
		Offset:  offset,
		Query:   query,
		HasMore: hasMore,
	}, nil
}

func loadAdminUsage(store *Store, userID, rawDay string, now time.Time) (AdminUsageResponse, *adminOpError) {
	day := now.UTC()
	if rawDay != "" {
		parsed, err := time.Parse("2006-01-02", rawDay)
		if err != nil {
			return AdminUsageResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "invalid day")
		}
		day = parsed
	}
	usage, ok, err := store.GetUsage(userID, day)
	if err != nil {
		return AdminUsageResponse{}, newAdminOpErr(ErrorReasonInternal, "usage lookup failed")
	}
	if !ok {
		usage = Usage{UserID: userID, Day: usageDay(day)}
	}
	return AdminUsageResponse{
		UserID:               usage.UserID,
		Day:                  usage.Day,
		Requests:             usage.Requests,
		Tokens:               usage.Tokens,
		EstimatedCostNanoUSD: usage.EstimatedCostNanoUSD,
		CostIncomplete:       usage.CostIncomplete,
	}, nil
}

func loadAuditEvents(cfg Config, store *Store, user AuthUser, source adminAuthSource, hasAfterID bool, afterID int64, limit int) ([]AuditEvent, *adminOpError) {
	operator, _, authErr := adminOperatorAuthorized(user, cfg, store)
	if authErr != nil {
		return nil, newAdminOpErr(ErrorReasonInternal, "role lookup failed")
	}
	if source == adminAuthCookie && !operator {
		return nil, &adminOpError{
			reason:     ErrorReasonPermissionDenied,
			message:    "owner access required",
			clearAdmin: true,
		}
	}
	// Tenant isolation: only an operator-designated admin sees the GLOBAL audit
	// log (every user's actor_id, IP, and target ids). A regular Cloud user gets
	// ONLY their own actor-scoped events — the endpoint used to return the whole
	// log to any authenticated bearer, a cross-tenant leak in multi-tenant Cloud.
	var (
		events []AuditEvent
		err    error
	)
	switch {
	case operator && hasAfterID:
		events, err = store.ListAuditEvents(afterID, limit)
	case operator:
		events, err = store.LatestAuditEvents(limit)
	case hasAfterID:
		events, err = store.ListAuditEventsForActor(user.ID, afterID, limit)
	default:
		events, err = store.LatestAuditEventsForActor(user.ID, limit)
	}
	if err != nil {
		return nil, newAdminOpErr(ErrorReasonInternal, "audit lookup failed")
	}
	return events, nil
}

func listAdminPendingDevices(store *Store, now time.Time) ([]AdminPendingDeviceResponse, *adminOpError) {
	devices, err := store.ListPendingDevices(now.UTC())
	if err != nil {
		return nil, newAdminOpErr(ErrorReasonInternal, "pending access lookup failed")
	}
	out := make([]AdminPendingDeviceResponse, 0, len(devices))
	for _, device := range devices {
		out = append(out, AdminPendingDeviceResponse{
			DeviceID:    device.DeviceID,
			Label:       device.Label,
			RequestedAt: formatTime(device.RequestedAt),
			ExpiresAt:   formatTime(device.ExpiresAt),
		})
	}
	return out, nil
}

func approveAdminPendingDevice(ctx context.Context, r *http.Request, store *Store, admin AuthUser, deviceID string, now time.Time) (AdminPendingDeviceDecisionResponse, *adminOpError) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "device id is required")
	}
	approved, code, err := approvePendingDeviceAsNewUser(store, deviceID, now.UTC())
	if err != nil {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "access approval failed")
	}
	if !approved {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "access request is no longer pending")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.access.approve", "pending_device", deviceID)
	return AdminPendingDeviceDecisionResponse{
		OK: true, Action: "approve", DeviceID: deviceID, PairingCode: code,
	}, nil
}

func rejectAdminPendingDevice(ctx context.Context, r *http.Request, store *Store, admin AuthUser, deviceID string) (AdminPendingDeviceDecisionResponse, *adminOpError) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "device id is required")
	}
	rejected, err := store.RejectPendingDevice(deviceID)
	if err != nil {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "access rejection failed")
	}
	if !rejected {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "access request is no longer pending")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.access.reject", "pending_device", deviceID)
	return AdminPendingDeviceDecisionResponse{
		OK: true, Action: "reject", DeviceID: deviceID,
	}, nil
}

func listAdminDevices(cfg Config, store *Store, admin AuthUser, userID string, limit int, now time.Time) ([]AdminDeviceResponse, *adminOpError) {
	var (
		devices []DeviceLifecycle
		err     error
	)
	if userID = strings.TrimSpace(userID); userID != "" {
		devices, err = store.DeviceLifecyclesForUser(userID)
	} else {
		devices, err = store.ListDeviceLifecycles(limit)
	}
	if err != nil {
		return nil, newAdminOpErr(ErrorReasonInternal, "device lookup failed")
	}
	out, err := deviceResponses(store, devices, callerOf(cfg, admin), now.UTC())
	if err != nil {
		return nil, newAdminOpErr(ErrorReasonInternal, "device lookup failed")
	}
	return out, nil
}

func getAdminUserAccess(cfg Config, store *Store, admin AuthUser, userID string, now time.Time) (AdminAccessView, *adminOpError) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return AdminAccessView{}, newAdminOpErr(ErrorReasonInvalidArgument, "user id is required")
	}
	view, found, err := buildAccessView(store, userID, callerOf(cfg, admin), now.UTC())
	if err != nil {
		return AdminAccessView{}, newAdminOpErr(ErrorReasonInternal, "access lookup failed")
	}
	if !found {
		return AdminAccessView{}, newAdminOpErr(ErrorReasonNotFound, "no such account")
	}
	return view, nil
}

func attachAdminPendingDevice(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, deviceID, userID string, now time.Time) (AdminPendingDeviceDecisionResponse, *adminOpError) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "device id is required")
	}
	attached, code, err := attachPendingDeviceToUser(store, deviceID, userID, callerOf(cfg, admin), now.UTC())
	if pe := pairingRefusalOpError(err); pe != nil {
		return AdminPendingDeviceDecisionResponse{}, pe
	}
	if err != nil {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "attach failed")
	}
	if !attached {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "access request is no longer pending")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.access.attach", "pending_device", deviceID+"->"+strings.TrimSpace(userID))
	return AdminPendingDeviceDecisionResponse{
		OK: true, Action: "attach", DeviceID: deviceID, PairingCode: code,
	}, nil
}

func reissueAdminPendingDevice(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, deviceID string, now time.Time) (AdminPendingDeviceDecisionResponse, *adminOpError) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "device id is required")
	}
	life, _, err := store.GetDeviceLifecycle(deviceID)
	if err != nil {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "reissue failed")
	}
	if account := strings.TrimSpace(life.UserID); account != "" {
		err := mayPairWith(store, account, callerOf(cfg, admin))
		if pe := pairingRefusalOpError(err); pe != nil {
			return AdminPendingDeviceDecisionResponse{}, pe
		}
		if err != nil {
			return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "reissue failed")
		}
	}
	code, ok, err := store.ReissuePairingCode(deviceID, now.UTC())
	if err != nil {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonInternal, "reissue failed")
	}
	if !ok {
		return AdminPendingDeviceDecisionResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "this request has no account to pair, or its code was already used")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.access.reissue", "pending_device", deviceID)
	return AdminPendingDeviceDecisionResponse{
		OK: true, Action: "reissue", DeviceID: deviceID, PairingCode: code,
	}, nil
}

func deleteAdminProvisionalUser(ctx context.Context, r *http.Request, cfg Config, store *Store, admin AuthUser, userID string) (AdminProvisionalDeleteResponse, *adminOpError) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonInvalidArgument, "user id is required")
	}
	if userID == admin.ID {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "you cannot delete your own account")
	}
	user, found, err := store.GetUserByID(userID)
	if err != nil {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonInternal, "account lookup failed")
	}
	if !found {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonNotFound, "no such account")
	}
	if !strings.HasPrefix(user.ID, "device:") {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "only provisional device accounts can be removed this way")
	}
	// The "device:" prefix is NOT proof of a provisional account: the
	// platform owner's id is literally "device:owner" (pkg/embed.OwnerAccountID),
	// so the prefix check alone let this door delete the one account that can
	// never be recreated. Found by adversarial review, 2026-08-17. Role is the
	// real test, and it matches the protection demote/suspend already carry.
	if user.Role == RoleOwner {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition, "the owner account cannot be removed")
	}
	workspaces, err := store.ListWorkspaces(userID, true)
	if err != nil {
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonInternal, "workspace lookup failed")
	}
	for _, ws := range workspaces {
		if ws.Deleted {
			continue
		}
		// A workspace that has been written to holds somebody's records.
		// Refuse and say so, rather than deciding on their behalf that a
		// device account's data does not count.
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonFailedPrecondition,
			"this account owns live workspace data — migrate or transfer it before removing the account")
	}
	if _, err := store.deleteAccountBy(callerOf(cfg, admin), userID); err != nil {
		if oe := ownerRefusalOpError(err); oe != nil {
			return AdminProvisionalDeleteResponse{}, oe
		}
		return AdminProvisionalDeleteResponse{}, newAdminOpErr(ErrorReasonInternal, "account removal failed")
	}
	auditFromAdminOp(ctx, r, store, admin, "admin.user.delete_provisional", "user", userID)
	return AdminProvisionalDeleteResponse{OK: true, UserID: userID}, nil
}
