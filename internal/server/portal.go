// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

// portalHandler serves the customer self-service portal SPA from cfg.PortalDir
// under the /portal/ prefix, mirroring the operator console: existing assets are
// served directly, and unknown sub-paths fall back to index.html for SPA routing.
// The same path-traversal guard as consoleHandler applies.
func portalHandler(cfg Config) http.Handler {
	return spaStaticHandler("/portal/", cfg.PortalDir)
}

// MeResponse is the customer portal's one-call dashboard payload: the authenticated
// user's own subscription and today's usage. It is scoped to the caller (no admin),
// carries no other users' data, and no secrets.
type MeResponse struct {
	UserID string `json:"userId"`
	// Suspended says that the operator has blocked the account. Nothing else about it is active then.
	Suspended    bool            `json:"suspended,omitempty"`
	Subscription MeSubscription  `json:"subscription"`
	Usage        MeUsageToday    `json:"usage"`
	Billing      MeBillingConfig `json:"billing"`
}

type MeSubscription struct {
	// Status: none | trialing | active | past_due | canceled (or "disabled" when
	// billing is off — a self-host/always-on deployment).
	Status           string `json:"status"`
	Plan             string `json:"plan,omitempty"`
	Provider         string `json:"provider,omitempty"`
	CurrentPeriodEnd string `json:"currentPeriodEnd,omitempty"`
	TrialEnd         string `json:"trialEnd,omitempty"`
	// Active is the entitlement verdict the client can trust for gating.
	Active bool `json:"active"`
}

type MeUsageToday struct {
	Day      string `json:"day"`
	Requests int64  `json:"requests"`
	Tokens   int64  `json:"tokens"`
}

type MeBillingConfig struct {
	Enabled          bool             `json:"enabled"`
	PaymentProviders []string         `json:"paymentProviders,omitempty"`
	Offer            *cloudoffer.Wire `json:"offer,omitempty"`
}

// handleMe serves GET /v1/me — the authenticated user's own account snapshot for
// the customer portal dashboard. Scoped strictly to the caller; no admin gate.
func handleMe(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		user, ok := httpBearerUser(r, cfg, store)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "missing bearer token")
			return
		}
		resp := MeResponse{
			UserID: user.ID,
			Billing: MeBillingConfig{
				Enabled:          cfg.Billing,
				PaymentProviders: cfg.ConfiguredPaymentProviders(),
				Offer:            cfg.AdvertisedCloudOffer(),
			},
		}
		now := time.Now().UTC()
		if store != nil {
			suspended, err := store.IsUserSuspended(user.ID)
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
				return
			}
			resp.Suspended = suspended
		}
		if !cfg.Billing || store == nil {
			resp.Subscription = MeSubscription{Status: "disabled", Active: !resp.Suspended}
		} else {
			sub, found, err := store.GetSubscription(user.ID)
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
				return
			}
			if !found {
				resp.Subscription = MeSubscription{Status: "none"}
			} else {
				resp.Subscription = MeSubscription{
					Status:           sub.Status,
					Plan:             sub.Plan,
					Provider:         sub.Provider,
					CurrentPeriodEnd: formatOptionalTime(sub.CurrentPeriodEnd),
					TrialEnd:         formatOptionalTime(sub.TrialEnd),
					Active:           !resp.Suspended && subscriptionCloudActive(sub, now),
				}
			}
		}
		if store != nil {
			if usage, found, err := store.GetUsage(user.ID, now); err == nil && found {
				resp.Usage = MeUsageToday{Day: usage.Day, Requests: usage.Requests, Tokens: usage.Tokens}
			} else {
				resp.Usage = MeUsageToday{Day: usageDay(now)}
			}
		}
		writeJSON(w, resp)
	}
}
