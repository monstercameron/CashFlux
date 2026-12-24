// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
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

// checkAdminCookieOriginCSRF verifies the same-origin and CSRF rules required
// for cookie-authenticated operator POST/mutation calls.
func checkAdminCookieOriginCSRF(w http.ResponseWriter, r *http.Request, cfg Config) bool {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !sameRequestOrigin(origin, r, cfg) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "operator mutations require the console origin")
		return false
	}
	if !validAdminCSRF(r) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
		return false
	}
	return true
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
		if !checkAdminCookieOriginCSRF(w, r, cfg) {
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
		resp, aerr := createAdminUserOp(r.Context(), r, cfg, store, admin, req, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := updateAdminUserOp(r.Context(), r, cfg, store, admin, target, req)
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := getAdminUserDetailOp(r.Context(), r, cfg, store, admin, target, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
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
		resp, aerr := getAdminUserUsageOp(r.Context(), r, store, admin, target, days, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := setAdminUserPlanOp(r.Context(), r, cfg, store, admin, target, req, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := revokeAdminUserSessionsOp(r.Context(), r, cfg, store, admin, target, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := setAdminUserSuspendedOp(r.Context(), r, cfg, store, admin, target, req.Suspended, time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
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
		resp, aerr := deleteAdminUserOp(r.Context(), r, cfg, store, admin, target)
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
	}
}
