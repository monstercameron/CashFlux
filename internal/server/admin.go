// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// AdminOverviewResponse is the JSON body returned by GET /v1/admin/overview.
type AdminOverviewResponse struct {
	TotalUsers   int64 `json:"totalUsers"`
	SubsActive   int64 `json:"subsActive"`
	SubsTrialing int64 `json:"subsTrialing"`
	SubsPastDue  int64 `json:"subsPastDue"`
	SubsCanceled int64 `json:"subsCanceled"`
	// EstimatedMRRCents is Income.Cents for consoles that do not know Income yet.
	EstimatedMRRCents int64 `json:"estimatedMrrCents"`
	// Income is left out when the server takes no payments.
	Income         *SubscriptionIncome `json:"income,omitempty"`
	TotalBlobBytes int64               `json:"totalBlobBytes"`
	TodayRequests  int64               `json:"todayRequests"`
	TodayTokens    int64               `json:"todayTokens"`
	Day            string              `json:"day"`
}

// AdminUsersResponse is the JSON body returned by GET /v1/admin/users.
type AdminUsersResponse struct {
	Users   []AdminUserRow `json:"users"`
	Limit   int            `json:"limit"`
	Offset  int            `json:"offset"`
	Query   string         `json:"query,omitempty"`
	HasMore bool           `json:"hasMore"`
}

// handleAdminOverview serves GET /v1/admin/overview — admin-gated, audited.
func handleAdminOverview(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := adminAuthorize(cfg, store, w, r, "admin.overview", "overview")
		if !ok {
			return
		}
		today := time.Now().UTC()
		stats, err := store.AdminOverview(today)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "overview lookup failed")
			return
		}
		income, err := store.SubscriptionIncome(cfg)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "income lookup failed")
			return
		}
		auditFromRequest(r, store, user, "admin.overview.read", "admin", "overview")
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
		writeJSON(w, response)
	}
}

// handleAdminUsers serves GET /v1/admin/users?limit=&offset= — admin-gated, audited.
// Defaults: limit=50, max=200. Returns no secrets, no AI ciphertext, no blob bytes.
func handleAdminUsers(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := adminAuthorize(cfg, store, w, r, "admin.users", "users")
		if !ok {
			return
		}
		limit := 50
		offset := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				limit = n
			}
		}
		if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
				offset = n
			}
		}
		// Cap and floor enforced inside ListUsers; mirror them here for the response.
		if limit > 200 {
			limit = 200
		}
		if limit <= 0 {
			limit = 50
		}
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		// Fetch one extra row to know whether a next page exists, without a COUNT.
		users, err := store.ListUsersFiltered(limit+1, offset, query)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "users lookup failed")
			return
		}
		hasMore := len(users) > limit
		if hasMore {
			users = users[:limit]
		}
		auditFromRequest(r, store, user, "admin.users.read", "admin", "users")
		writeJSON(w, AdminUsersResponse{
			Users:   users,
			Limit:   limit,
			Offset:  offset,
			Query:   query,
			HasMore: hasMore,
		})
	}
}
