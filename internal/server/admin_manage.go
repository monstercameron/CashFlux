// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// This file adds the admin *management* surface on top of the read-only overview/users
// list in admin.go: a single-user detail view, per-user usage analytics, and the
// account actions (set plan, revoke sessions, delete) an operator needs to actually
// maintain the business from the console. Every handler is admin-gated and audited,
// mirroring the guard pattern in admin.go. No secrets, AI ciphertext, or blob bytes are
// ever returned.

// AdminUserDetailResponse is the JSON body for GET /v1/admin/users/{id}: the user's
// profile plus subscription, storage, workspace count, and today's usage — a support
// agent's at-a-glance account summary.
type AdminUserDetailResponse struct {
	ID                 string `json:"id"`
	Provider           string `json:"provider"`
	Email              string `json:"email"`
	CreatedAt          string `json:"createdAt"`
	Username           string `json:"username,omitempty"`
	Role               string `json:"role"`
	SubscriptionPlan   string `json:"subscriptionPlan,omitempty"`
	SubscriptionStatus string `json:"subscriptionStatus,omitempty"`
	CurrentPeriodEnd   string `json:"currentPeriodEnd,omitempty"`
	TrialEnd           string `json:"trialEnd,omitempty"`
	WorkspaceCount     int    `json:"workspaceCount"`
	BlobBytes          int64  `json:"blobBytes"`
	// BlobBytesLimit is the storage quota that applies to this user's plan
	// (TODOS.md C439 — Config.StorageLimitForPlan; see accountservice.go's
	// GetEntitlement for the client-facing twin of this figure). Zero means
	// unlimited, matching StorageMaxBytes's existing convention.
	BlobBytesLimit                 int64 `json:"blobBytesLimit"`
	UsageTodayRequests             int64 `json:"usageTodayRequests"`
	UsageTodayTokens               int64 `json:"usageTodayTokens"`
	UsageTodayEstimatedCostNanoUSD int64 `json:"usageTodayEstimatedCostNanoUsd"`
	UsageTodayCostIncomplete       bool  `json:"usageTodayCostIncomplete"`
	Suspended                      bool  `json:"suspended"`
}

// AdminUsageHistoryResponse is the JSON body for GET /v1/admin/users/{id}/usage: a
// newest-first window of daily usage rows for charting per-user activity.
type AdminUsageHistoryResponse struct {
	UserID string  `json:"userId"`
	Days   int     `json:"days"`
	Usage  []Usage `json:"usage"`
}

// AdminActionResponse is the uniform JSON body for a management action.
type AdminActionResponse struct {
	OK     bool   `json:"ok"`
	Action string `json:"action"`
	UserID string `json:"userId"`
	Detail string `json:"detail,omitempty"`
}

// AdminSetPlanRequest is the body of POST /v1/admin/users/{id}/plan — an operator
// override of the plan/status on an existing subscription (Stripe stays the source of
// truth for billing; this is a manual correction, e.g. comp or status fix).
type AdminSetPlanRequest struct {
	Plan   string `json:"plan"`
	Status string `json:"status"`
}

// AdminCreateUserRequest is the operator-supplied identity for a new local
// username/password account.
type AdminCreateUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// AdminCreateUserResponse returns the created account and its one-time recovery
// code. The server stores only the bcrypt hash; callers must display the plaintext
// exactly once.
type AdminCreateUserResponse struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	RecoveryCode string `json:"recoveryCode"`
}

// AdminUpdateUserRequest changes identity fields on an existing account. Blank
// values are left unchanged.
type AdminUpdateUserRequest struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

// adminAuthorize runs the shared admin gate for routes without an {id} target.
func adminAuthorize(cfg Config, store *Store, w http.ResponseWriter, r *http.Request, action, resource string) (AuthUser, bool) {
	if !writeCORS(w, r, cfg) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
		return AuthUser{}, false
	}
	if store == nil {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
		return AuthUser{}, false
	}
	user, source, ok := adminRequestUser(r, cfg, store)
	if !ok {
		writeErrorJSON(w, ErrorReasonUnauthenticated, "operator session is missing or invalid")
		return AuthUser{}, false
	}
	if source == adminAuthCookie && r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !sameRequestOrigin(origin, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "operator mutations require the console origin")
			return AuthUser{}, false
		}
		if !validAdminCSRF(r) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
			return AuthUser{}, false
		}
	}
	authorized, _, err := adminOperatorAuthorized(user, cfg, store)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "role lookup failed")
		return AuthUser{}, false
	}
	if !authorized {
		auditFromRequest(r, store, user, action+".denied", "admin", resource)
		if source == adminAuthCookie {
			clearAdminSessionCookies(w, requestIsSecure(r))
		}
		writeErrorJSON(w, ErrorReasonPermissionDenied, "admin access required")
		return AuthUser{}, false
	}
	return user, true
}

// adminGuard runs the shared admin gate (CORS, store, bearer, operator authority)
// and resolves the target user id from the {id} path value. In self-host token
// mode the configured static bearer is the operator credential; session users
// still require an explicit AdminUserIDs entry. On failure it has already written
// the error response and returns ok=false. action/resource label the audit entry
// on denial.
func adminGuard(cfg Config, store *Store, w http.ResponseWriter, r *http.Request, action, resource string) (AuthUser, string, bool) {
	user, ok := adminAuthorize(cfg, store, w, r, action, resource)
	if !ok {
		return AuthUser{}, "", false
	}
	target := strings.TrimSpace(r.PathValue("id"))
	if target == "" {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "user id is required")
		return AuthUser{}, "", false
	}
	return user, target, true
}

// handleAdminUserCreate serves POST /v1/admin/users. It creates a normal local
// account that can immediately use AuthService.Login and returns a recovery code
// once so the operator can hand the user both credentials out of band.
func handleAdminUserCreate(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := adminAuthorize(cfg, store, w, r, "admin.user.create", "users")
		if !ok {
			return
		}
		var req AdminCreateUserRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid request body")
			return
		}
		req.Username = strings.TrimSpace(req.Username)
		req.Role = strings.TrimSpace(req.Role)
		if req.Role == "" {
			req.Role = RoleMember
		}
		if req.Username == "" || req.Password == "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "username and password are required")
			return
		}
		if len(req.Username) > maxUsernameLength {
			writeErrorJSON(w, ErrorReasonInvalidArgument, fmt.Sprintf("username must be at most %d characters", maxUsernameLength))
			return
		}
		if len(req.Password) < minLocalPasswordLength {
			writeErrorJSON(w, ErrorReasonInvalidArgument, fmt.Sprintf("password must be at least %d characters", minLocalPasswordLength))
			return
		}
		if !ValidRole(req.Role) {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "role must be one of: owner, member, viewer")
			return
		}
		passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "password hashing failed")
			return
		}
		recoveryCode, err := generateRecoveryCode()
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "recovery code generation failed")
			return
		}
		recoveryHash, err := bcrypt.GenerateFromPassword([]byte(recoveryCode), bcrypt.DefaultCost)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "recovery code hashing failed")
			return
		}
		user, err := store.createLocalUserBy(callerOf(cfg, admin), req.Username, string(passwordHash), string(recoveryHash), req.Role, time.Now().UTC())
		if writeOwnerRefusal(w, err) {
			auditFromRequest(r, store, admin, "admin.user.create.denied", "user", req.Username)
			return
		}
		if errors.Is(err, ErrUsernameTaken) {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "username is already registered")
			return
		}
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "account creation failed")
			return
		}
		auditFromRequest(r, store, admin, "admin.user.create", "user", user.ID)
		writeJSON(w, AdminCreateUserResponse{
			ID: user.ID, Username: user.Username, Role: user.Role, RecoveryCode: recoveryCode,
		})
	}
}

// handleAdminUserUpdate serves PATCH /v1/admin/users/{id}. Username and role are
// updated atomically so a failed collision cannot partially change permissions.
func handleAdminUserUpdate(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.update", "user")
		if !ok {
			return
		}
		var req AdminUpdateUserRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid request body")
			return
		}
		req.Username, req.Role = strings.TrimSpace(req.Username), strings.TrimSpace(req.Role)
		if req.Username == "" && req.Role == "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "username or role is required")
			return
		}
		if len(req.Username) > maxUsernameLength {
			writeErrorJSON(w, ErrorReasonInvalidArgument, fmt.Sprintf("username must be at most %d characters", maxUsernameLength))
			return
		}
		if req.Role != "" && !ValidRole(req.Role) {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "role must be one of: owner, member, viewer")
			return
		}
		if target == admin.ID && req.Role != "" && req.Role != RoleOwner {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "an admin cannot demote their own account")
			return
		}
		err := store.updateUserIdentityBy(callerOf(cfg, admin), target, req.Username, req.Role)
		switch {
		case writeOwnerRefusal(w, err):
			auditFromRequest(r, store, admin, "admin.user.update.denied", "user", target)
			return
		case errors.Is(err, ErrUsernameTaken):
			writeErrorJSON(w, ErrorReasonInvalidArgument, "username is already registered")
			return
		case errors.Is(err, ErrUserNotFound):
			writeErrorJSON(w, ErrorReasonNotFound, "user not found")
			return
		case err != nil:
			writeErrorJSON(w, ErrorReasonInternal, "account update failed")
			return
		}
		auditFromRequest(r, store, admin, "admin.user.update", "user", target)
		writeJSON(w, AdminActionResponse{OK: true, Action: "update", UserID: target})
	}
}

// handleAdminDevSeed serves POST /v1/admin/dev/seed — a DEV-ONLY helper that populates
// the store with demo users, subscriptions, and usage so the operator console isn't
// empty during local development. Returns 404 unless DevMode is on (so it never exists
// in production), and is otherwise admin-gated. Idempotent: skips if users already exist.
func handleAdminDevSeed(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !cfg.DevMode {
			writeErrorJSON(w, ErrorReasonNotFound, "not found")
			return
		}
		// Own guard (not adminGuard, which requires an {id} path value this route lacks).
		admin, ok := adminAuthorize(cfg, store, w, r, "admin.dev.seed", "dev")
		if !ok {
			return
		}
		existing, err := store.ListUsers(1, 0)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "seed precheck failed")
			return
		}
		if len(existing) > 0 {
			writeJSON(w, AdminActionResponse{OK: true, Action: "seed", Detail: "store already has users; skipped"})
			return
		}
		n, err := seedDemoData(store, time.Now().UTC())
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "seed failed: "+err.Error())
			return
		}
		auditFromRequest(r, store, admin, "admin.dev.seed", "dev", "demo-users")
		writeJSON(w, AdminActionResponse{OK: true, Action: "seed", Detail: fmt.Sprintf("seeded %d demo users", n)})
	}
}

// seedDemoData inserts a spread of demo users with subscriptions and recent usage.
func seedDemoData(store *Store, now time.Time) (int, error) {
	type demo struct {
		id, provider, email, plan, status string
		reqs, toks                        int64
	}
	demos := []demo{
		{"demo-alice", "github", "alice@demo.dev", planMonthly, "active", 42, 18400},
		{"demo-bob", "google", "bob@demo.dev", planAnnual, "active", 17, 9100},
		{"demo-carol", "github", "carol@demo.dev", planMonthly, "trialing", 88, 31200},
		{"demo-dave", "google", "dave@demo.dev", planMonthly, "past_due", 4, 1200},
		{"demo-erin", "github", "erin@demo.dev", planAnnual, "canceled", 0, 0},
		{"demo-frank", "google", "frank@demo.dev", planMonthly, "active", 61, 24800},
		{"demo-grace", "github", "grace@demo.dev", planAnnual, "active", 9, 5300},
		{"demo-heidi", "google", "heidi@demo.dev", planMonthly, "trialing", 130, 47600},
	}
	count := 0
	for i, d := range demos {
		created := now.AddDate(0, 0, -(i*9 + 3))
		if err := store.UpsertUser(User{ID: d.id, Provider: d.provider, Subject: d.id, Email: d.email, CreatedAt: created}); err != nil {
			return count, err
		}
		if err := store.PutSubscription(Subscription{
			UserID: d.id, ProviderCustomer: "cus_" + d.id, ProviderSubscription: "sub_" + d.id,
			Status: d.status, Plan: d.plan, CurrentPeriodEnd: now.AddDate(0, 0, 20), UpdatedAt: now,
		}); err != nil {
			return count, err
		}
		// Spread usage across the last 12 days so the per-user usage chart has shape.
		for day := 0; day < 12; day++ {
			req := d.reqs - int64(day*2)
			tok := d.toks - int64(day*900)
			if req < 0 {
				req = 0
			}
			if tok < 0 {
				tok = 0
			}
			if req == 0 && tok == 0 {
				continue
			}
			if _, err := store.AddUsage(d.id, now.AddDate(0, 0, -day), req, tok); err != nil {
				return count, err
			}
		}
		count++
	}
	return count, nil
}

// handleAdminUserDetail serves GET /v1/admin/users/{id}.
func handleAdminUserDetail(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.detail", "user")
		if !ok {
			return
		}
		u, found, err := store.GetUserByID(target)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "user lookup failed")
			return
		}
		if !found {
			writeErrorJSON(w, ErrorReasonNotFound, "user not found")
			return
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
		if usage, ok, err := store.GetUsage(target, time.Now().UTC()); err == nil && ok {
			resp.UsageTodayRequests = usage.Requests
			resp.UsageTodayTokens = usage.Tokens
			resp.UsageTodayEstimatedCostNanoUSD = usage.EstimatedCostNanoUSD
			resp.UsageTodayCostIncomplete = usage.CostIncomplete
		}
		auditFromRequest(r, store, admin, "admin.user.detail.read", "user", target)
		writeJSON(w, resp)
	}
}

// handleAdminUserUsage serves GET /v1/admin/users/{id}/usage?days=N (default 30, max 365).
func handleAdminUserUsage(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.usage", "user")
		if !ok {
			return
		}
		days := 30
		if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				days = n
			}
		}
		if days > 365 {
			days = 365
		}
		since := time.Now().UTC().AddDate(0, 0, -(days - 1))
		usage, err := store.ListUserUsage(target, since)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "usage lookup failed")
			return
		}
		auditFromRequest(r, store, admin, "admin.user.usage.read", "user", target)
		writeJSON(w, AdminUsageHistoryResponse{UserID: target, Days: days, Usage: usage})
	}
}

// handleAdminUserSetPlan serves POST /v1/admin/users/{id}/plan — overrides the plan
// and/or status on the user's existing subscription. Requires an existing subscription
// (Stripe creates it); this is a correction, not a creation.
func handleAdminUserSetPlan(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.setPlan", "user")
		if !ok {
			return
		}
		var req AdminSetPlanRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid request body")
			return
		}
		req.Plan = strings.TrimSpace(req.Plan)
		req.Status = strings.TrimSpace(req.Status)
		if req.Plan == "" && req.Status == "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "plan or status is required")
			return
		}
		if req.Status != "" && !validSubscriptionStatus(req.Status) {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "status must be one of: active, trialing, past_due, canceled, revoked, none")
			return
		}
		sub, found, err := store.GetSubscription(target)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
			return
		}
		action := "setPlan"
		if !found {
			// No subscription yet: an operator setting a plan/status creates one — the
			// comp/manual path. Synthesize a provider-neutral "manual" record with
			// unique customer/subscription ids so the UNIQUE constraints hold, and sane
			// defaults (perpetual active with no period end) when only one field is given.
			sub = Subscription{
				UserID:               target,
				Provider:             manualProvider,
				ProviderCustomer:     "manual:" + target,
				ProviderSubscription: "manual:" + target,
				Status:               "active",
				Plan:                 "comp",
			}
			action = "createPlan"
		}
		if req.Plan != "" {
			sub.Plan = req.Plan
		}
		if req.Status != "" {
			sub.Status = strings.ToLower(req.Status)
		}
		sub.UpdatedAt = time.Now().UTC()
		if err := store.PutSubscription(sub); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "subscription update failed")
			return
		}
		auditFromRequest(r, store, admin, "admin.user."+action, "user", target)
		writeJSON(w, AdminActionResponse{OK: true, Action: action, UserID: target, Detail: sub.Plan + "/" + sub.Status})
	}
}

// handleAdminUserRevokeSessions serves POST /v1/admin/users/{id}/revoke-sessions —
// invalidates all of a user's refresh sessions (forces re-login on every device).
func handleAdminUserRevokeSessions(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.revokeSessions", "user")
		if !ok {
			return
		}
		if _, found, err := store.GetUserByID(target); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "user lookup failed")
			return
		} else if !found {
			writeErrorJSON(w, ErrorReasonNotFound, "user not found")
			return
		}
		if err := store.RevokeRefreshSessionsForUser(target, time.Now().UTC()); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "revoke failed")
			return
		}
		auditFromRequest(r, store, admin, "admin.user.revokeSessions", "user", target)
		writeJSON(w, AdminActionResponse{OK: true, Action: "revokeSessions", UserID: target})
	}
}

// AdminSuspendRequest toggles a user's suspension. suspended=true blocks the
// account; suspended=false reinstates it.
type AdminSuspendRequest struct {
	Suspended bool `json:"suspended"`
}

// handleAdminUserSuspend serves POST /v1/admin/users/{id}/suspend — a reversible
// account block. Suspending also revokes every session (immediate logout); the
// suspension marker then blocks new logins and denies the cloud entitlement. An
// admin cannot change the suspension of their own account, in either direction.
func handleAdminUserSuspend(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.suspend", "user")
		if !ok {
			return
		}
		var req AdminSuspendRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "invalid request body")
			return
		}
		if target == admin.ID {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "an admin cannot change the suspension of their own account")
			return
		}
		now := time.Now().UTC()
		if err := store.setUserSuspendedBy(callerOf(cfg, admin), target, req.Suspended, now); writeOwnerRefusal(w, err) {
			auditFromRequest(r, store, admin, "admin.user.suspend.denied", "user", target)
			return
		} else if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "suspend update failed")
			return
		}
		action := "reinstate"
		if req.Suspended {
			action = "suspend"
		}
		auditFromRequest(r, store, admin, "admin.user."+action, "user", target)
		if req.Suspended {
			// Log the account out everywhere the moment it is blocked.
			if err := store.RevokeRefreshSessionsForUser(target, now); err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "session revoke failed")
				return
			}
		}
		writeJSON(w, AdminActionResponse{OK: true, Action: action, UserID: target})
	}
}

// handleAdminUserDelete serves DELETE /v1/admin/users/{id} — hard-deletes the account
// and all its server-side data. Destructive and audited; an admin cannot delete their
// own account through this route (guards against accidental self-lockout).
func handleAdminUserDelete(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, target, ok := adminGuard(cfg, store, w, r, "admin.user.delete", "user")
		if !ok {
			return
		}
		if target == admin.ID {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "an admin cannot delete their own account here")
			return
		}
		existed, err := store.deleteAccountBy(callerOf(cfg, admin), target)
		if writeOwnerRefusal(w, err) {
			auditFromRequest(r, store, admin, "admin.user.delete.denied", "user", target)
			return
		}
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "delete failed")
			return
		}
		if !existed {
			writeErrorJSON(w, ErrorReasonNotFound, "user not found")
			return
		}
		auditFromRequest(r, store, admin, "admin.user.delete", "user", target)
		writeJSON(w, AdminActionResponse{OK: true, Action: "delete", UserID: target})
	}
}
