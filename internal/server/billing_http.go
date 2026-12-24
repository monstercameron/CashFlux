// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

const stripeSignatureHeader = "Stripe-Signature"
const idempotencyKeyHeader = "Idempotency-Key"
const maxIdempotencyKeyLength = 128

// errBillingUpstream marks a transient failure talking to a payment provider
// during webhook handling so the route answers 503 and leaves the event
// unrecorded for retry instead of rejecting it as a 400 client error.
var errBillingUpstream = errors.New("billing upstream unavailable")

type billingSessionResponse struct {
	URL string `json:"url"`
}

type checkoutRequest struct {
	Interval string `json:"interval"`
}

func handleBillingCheckout(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedBillingRequest(w, r, cfg, store)
		if !ok {
			return
		}
		if !accountInUse(w, store, user.ID) {
			return
		}
		var req checkoutRequest
		if !decodeOptionalJSONBody(w, r, &req, 64<<10) {
			return
		}
		provider, ok := billingProviderFromRequest(w, cfg, r)
		if !ok {
			return
		}
		// Validate the interval up front so a bad value is a clean 400 (matching the
		// prior contract) before any allow-check or upstream call.
		if _, _, err := stripePriceForIntervalValue(cfg, req.Interval); err != nil && provider.Name() == "stripe" && strings.Contains(err.Error(), "interval is invalid") {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "billing interval is invalid")
			return
		}
		if !allowBillingCheckout(w, store, user.ID) {
			return
		}
		trialDays, err := checkoutTrialDays(store, user.ID, cloudoffer.Current())
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
			return
		}
		requestHash := billingRequestHash("checkout", user.ID, provider.Name(), req.Interval)
		if replayBillingIdempotency(w, r, store, user.ID, requestHash) {
			return
		}
		sessionURL, _, err := provider.Checkout(r.Context(), cfg, user.ID, req.Interval, trialDays)
		if err != nil {
			if isBillingConfigError(err) {
				writeErrorJSON(w, ErrorReasonInvalidArgument, err.Error())
			} else {
				writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotBought, "checkout session failed"))
			}
			return
		}
		writeBillingSession(w, r, store, user.ID, requestHash, billingSessionResponse{URL: sessionURL})
	}
}

// billingProviderFromRequest resolves the payment provider for a checkout request
// from the ?provider= query (default stripe) and confirms it is configured.
func billingProviderFromRequest(w http.ResponseWriter, cfg Config, r *http.Request) (PaymentProvider, bool) {
	provider, ok := paymentProvider(strings.TrimSpace(r.URL.Query().Get("provider")))
	if !ok {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "unknown payment provider")
		return nil, false
	}
	if !provider.Configured(cfg) {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "payment provider is not configured")
		return nil, false
	}
	if err := ensureBillingOffer(r.Context(), cfg, provider.Name()); err != nil {
		if errors.Is(err, errBillingOfferUnavailable) {
			writeErrorJSON(w, ErrorReasonUpstreamUnavailable, err.Error())
		} else {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, err.Error())
		}
		return nil, false
	}
	return provider, true
}

// isBillingConfigError reports whether a provider error is a caller/config problem
// (bad interval, unconfigured plan) rather than an upstream/network failure, so
// the handler can return 4xx-invalid vs 502-upstream appropriately.
func isBillingConfigError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "interval is invalid") || strings.Contains(msg, "is not configured")
}

func allowBillingCheckout(w http.ResponseWriter, store *Store, userID string) bool {
	ok, reason, err := checkoutAllowed(store, userID)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
		return false
	}
	if !ok {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, reason)
	}
	return ok
}

// checkoutAllowed is the transport-free twin of allowBillingCheckout (shared
// by the REST /v1/billing/checkout handler and BillingService.
// CreateCheckoutSession so the "can this user start a new checkout" rule
// lives in exactly one place): ok is false if the user already has a trial
// on record or an active/trialing/past_due subscription, with reason set to
// a human-readable explanation.
func checkoutAllowed(store *Store, userID string) (ok bool, reason string, err error) {
	sub, found, err := store.GetSubscription(userID)
	if err != nil {
		return false, "", err
	}
	if !found {
		return true, "", nil
	}
	if !sub.TrialEnd.IsZero() {
		return false, "cloud trial already used", nil
	}
	switch strings.TrimSpace(sub.Status) {
	case "active", "trialing", "past_due":
		return false, "cloud subscription is already active", nil
	default:
		return true, "", nil
	}
}

// checkoutTrialDays returns offer.TrialDays only for an account that has not
// already had a trial; accounts with a prior trial get 0 days.
func checkoutTrialDays(store *Store, userID string, offer cloudoffer.Offer) (int, error) {
	if offer.TrialDays <= 0 {
		return 0, nil
	}
	sub, found, err := store.GetSubscription(userID)
	if err != nil {
		return 0, err
	}
	if !found {
		return offer.TrialDays, nil
	}
	if !sub.TrialEnd.IsZero() || strings.EqualFold(strings.TrimSpace(sub.Status), "trialing") {
		return 0, nil
	}
	return offer.TrialDays, nil
}

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	if r.Body == nil {
		return true
	}
	if contentType := strings.TrimSpace(r.Header.Get("Content-Type")); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || !strings.EqualFold(mediaType, "application/json") {
			writeErrorJSON(w, ErrorReasonUnsupportedMedia, "request content type must be application/json")
			return false
		}
	}
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(reader)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErrorJSON(w, ErrorReasonPayloadTooLarge, "request body is too large")
			return false
		}
		writeErrorJSON(w, ErrorReasonInvalidArgument, "request body must be valid JSON")
		return false
	}
	var extra struct{}
	if err := dec.Decode(&extra); err != io.EOF {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "request body must contain a single JSON object")
		return false
	}
	return true
}

func handleBillingPortal(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedBillingRequest(w, r, cfg, store)
		if !ok {
			return
		}
		suspended, err := store.IsUserSuspended(user.ID)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
			return
		}
		sub, ok, err := store.GetSubscription(user.ID)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
			return
		}
		if suspended {
			// A suspended account may still open the billing portal to cancel a
			// running paid subscription, and is refused otherwise.
			if !ok || strings.TrimSpace(sub.ProviderCustomer) == "" || !subscriptionIsRunning(sub) {
				writeErrorJSON(w, ErrorReasonPermissionDenied, "account is suspended")
				return
			}
		} else if !ok || strings.TrimSpace(sub.ProviderCustomer) == "" {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "no active subscription to manage")
			return
		}
		// The manage/cancel surface belongs to whichever provider owns the existing
		// subscription, not a request param.
		provider, ok := paymentProvider(sub.Provider)
		if !ok || !provider.Configured(cfg) {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "payment provider is not configured")
			return
		}
		requestHash := billingRequestHash("portal", user.ID, provider.Name(), sub.ProviderCustomer)
		if replayBillingIdempotency(w, r, store, user.ID, requestHash) {
			return
		}
		sessionURL, err := provider.Portal(r.Context(), cfg, sub)
		if err != nil {
			writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotBought, "portal session failed"))
			return
		}
		writeBillingSession(w, r, store, user.ID, requestHash, billingSessionResponse{URL: sessionURL})
	}
}

func billingRequestHash(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func replayBillingIdempotency(w http.ResponseWriter, r *http.Request, store *Store, userID, requestHash string) bool {
	key := strings.TrimSpace(r.Header.Get(idempotencyKeyHeader))
	if key == "" {
		return false
	}
	if len(key) > maxIdempotencyKeyLength {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "idempotency key is too long")
		return true
	}
	result, ok, err := store.GetIdempotencyResult(userID, r.URL.Path, key)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "idempotency lookup failed")
		return true
	}
	if !ok {
		return false
	}
	if result.RequestHash != requestHash {
		writeErrorJSON(w, ErrorReasonInvalidArgument, "idempotency key was used for a different request")
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.ResponseBody)
	return true
}

func writeBillingSession(w http.ResponseWriter, r *http.Request, store *Store, userID, requestHash string, response billingSessionResponse) {
	data, err := json.Marshal(response)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "encode billing response")
		return
	}
	if key := strings.TrimSpace(r.Header.Get(idempotencyKeyHeader)); key != "" && len(key) <= maxIdempotencyKeyLength {
		if err := store.PutIdempotencyResult(IdempotencyResult{
			UserID:       userID,
			Route:        r.URL.Path,
			Key:          key,
			RequestHash:  requestHash,
			ResponseBody: append(data, '\n'),
			CreatedAt:    time.Now().UTC(),
		}); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "idempotency store failed")
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(data, '\n'))
}

func authorizedBillingRequest(w http.ResponseWriter, r *http.Request, cfg Config, store *Store) (AuthUser, bool) {
	if !writeCORS(w, r, cfg) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
		return AuthUser{}, false
	}
	if store == nil {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
		return AuthUser{}, false
	}
	if !cfg.Billing {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "billing is disabled")
		return AuthUser{}, false
	}
	// Provider-specific configuration is checked per-provider in
	// billingProviderFromRequest / at portal time, so this gate no longer requires
	// Stripe specifically — a PayPal-only deployment is valid.
	user, ok := httpBearerUser(r, cfg, store)
	if !ok {
		writeErrorJSON(w, ErrorReasonUnauthenticated, "missing bearer token")
		return AuthUser{}, false
	}
	SetLogScope(r.Context(), LogScope{UserID: user.ID})
	return user, true
}

func subscriptionIsRunning(sub Subscription) bool {
	switch strings.ToLower(strings.TrimSpace(sub.Status)) {
	case "active", "trialing", "past_due":
		return true
	default:
		return false
	}
}

// billingStatusResponse is the client-facing subscription snapshot returned by
// GET /v1/billing/status so the app can render trial/past-due/canceled banners and
// the graceful downgrade-to-local state (§7.11). Status is one of:
// disabled (self-host, billing off → always-on) | none | trialing | active |
// past_due | canceled | revoked.
type billingStatusResponse struct {
	Status           string `json:"status"`
	Plan             string `json:"plan,omitempty"`
	CurrentPeriodEnd string `json:"currentPeriodEnd,omitempty"`
	TrialEnd         string `json:"trialEnd,omitempty"`
	Active           bool   `json:"active"`
}

// handleBillingStatus reports the authenticated user's subscription state. Unlike
// checkout/portal it does NOT require Stripe to be configured: a billing-disabled
// self-host returns "disabled" (always-on), and a user with no subscription
// returns "none" — so the client can branch its Cloud UI without a Stripe key.
func handleBillingStatus(cfg Config, store *Store) http.HandlerFunc {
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
		if !cfg.Billing || store == nil {
			writeJSON(w, billingStatusResponse{Status: "disabled", Active: true})
			return
		}
		sub, found, err := store.GetSubscription(user.ID)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "subscription lookup failed")
			return
		}
		if !found {
			writeJSON(w, billingStatusResponse{Status: "none"})
			return
		}
		resp := billingStatusResponse{
			Status: sub.Status,
			Plan:   sub.Plan,
			Active: subscriptionCloudActive(sub, time.Now().UTC()),
		}
		if !sub.CurrentPeriodEnd.IsZero() {
			resp.CurrentPeriodEnd = sub.CurrentPeriodEnd.UTC().Format(time.RFC3339)
		}
		if !sub.TrialEnd.IsZero() {
			resp.TrialEnd = sub.TrialEnd.UTC().Format(time.RFC3339)
		}
		writeJSON(w, resp)
	}
}

// stripeHTTPClient bounds every Stripe API call with an explicit timeout so a
// hung upstream can't pin a request goroutine.
var stripeHTTPClient = newOutboundClient(20 * time.Second)

func createStripeSession(ctx context.Context, cfg Config, path string, form url.Values) (string, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.StripeAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.stripe.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.StripeSecretKey))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := stripeHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		// Surface Stripe's error message (truncated) so misconfig (bad price id, bad
		// key) is diagnosable from logs instead of a bare status code.
		return "", fmt.Errorf("stripe status %d: %s", resp.StatusCode, stripeErrorMessage(data))
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", err
	}
	if strings.TrimSpace(out.URL) == "" {
		return "", fmt.Errorf("stripe session missing url")
	}
	return strings.TrimSpace(out.URL), nil
}

// stripeErrorMessage extracts Stripe's human-readable error message from an API
// error body ({"error":{"message":"..."}}), truncated, or falls back to a short
// raw snippet. Never returns secrets — Stripe error messages don't echo the key.
func stripeErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil {
		if msg := strings.TrimSpace(parsed.Error.Message); msg != "" {
			if len(msg) > 200 {
				msg = msg[:200]
			}
			return msg
		}
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 120 {
		snippet = snippet[:120]
	}
	return snippet
}

type stripeEvent struct {
	ID string `json:"id"`
	// Created is the Stripe-assigned event timestamp (epoch seconds). It is the
	// ordering guard for out-of-order webhook delivery — see
	// subscriptionEventIsStale/Subscription.LastEventAt (TODOS.md C430).
	Created int64  `json:"created"`
	Type    string `json:"type"`
	Data    struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// subscriptionEventIsStale reports whether eventTime is not newer than the last
// event already applied to sub, so a delayed/reordered webhook retry can't
// overwrite a subscription with older state (e.g. a slow "past_due" retry
// arriving after a newer "canceled" event must not un-cancel the row).
// A zero eventTime (provider didn't supply one) is treated as "not stale" —
// we have no ordering signal, so we fall back to applying it (matching the
// prior last-write-wins behavior) rather than silently dropping the update.
func subscriptionEventIsStale(previous Subscription, hadPrevious bool, eventTime time.Time) bool {
	return hadPrevious && !eventTime.IsZero() && !previous.LastEventAt.IsZero() && !eventTime.After(previous.LastEventAt)
}

const provisionalCheckoutGrace = 24 * time.Hour

// isProvisionalCheckoutSubscription reports whether sub holds an unconfirmed
// checkout row or a bounded provisional checkout window that a subscription
// event with Stripe's authoritative period end should still fill in.
func isProvisionalCheckoutSubscription(sub Subscription) bool {
	switch strings.ToLower(strings.TrimSpace(sub.Status)) {
	case "incomplete", "incomplete_expired":
		return sub.CurrentPeriodEnd.IsZero() && sub.TrialEnd.IsZero()
	case "active":
		if !sub.TrialEnd.IsZero() {
			return false
		}
		return sub.CurrentPeriodEnd.IsZero() ||
			(!sub.LastEventAt.IsZero() && sub.CurrentPeriodEnd.Equal(sub.LastEventAt.Add(provisionalCheckoutGrace))) ||
			(!sub.UpdatedAt.IsZero() && sub.CurrentPeriodEnd.Equal(sub.UpdatedAt.Add(provisionalCheckoutGrace)))
	case "trialing":
		if !sub.CurrentPeriodEnd.IsZero() {
			return false
		}
		return sub.TrialEnd.IsZero() ||
			(!sub.LastEventAt.IsZero() && sub.TrialEnd.Equal(sub.LastEventAt.Add(provisionalCheckoutGrace))) ||
			(!sub.UpdatedAt.IsZero() && sub.TrialEnd.Equal(sub.UpdatedAt.Add(provisionalCheckoutGrace)))
	default:
		return false
	}
}

// fillsInCheckout reports whether an event of a subscription says until when it runs, while the
// subscription is known from its checkout alone. The checkout is often dated a moment after the first
// event of the subscription, which still has to fill in how it stands.
func fillsInCheckout(known Subscription, sub stripeSubscriptionObject) bool {
	return isProvisionalCheckoutSubscription(known) && (sub.CurrentPeriodEnd > 0 || sub.TrialEnd > 0)
}

// checkoutSessionSubscriptionStatus derives the initial subscription status from
// Stripe's checkout session event type and payment_status. Metadata never raises
// an unpaid or unspecified payment_status to active or trialing.
func checkoutSessionSubscriptionStatus(eventType string, session stripeCheckoutSessionObject) string {
	switch strings.TrimSpace(eventType) {
	case "checkout.session.async_payment_failed":
		return "incomplete_expired"
	case "checkout.session.async_payment_succeeded":
		switch strings.ToLower(strings.TrimSpace(session.PaymentStatus)) {
		case "paid", "":
			return "active"
		case "no_payment_required":
			return "trialing"
		default:
			return "incomplete"
		}
	default:
		switch strings.ToLower(strings.TrimSpace(session.PaymentStatus)) {
		case "paid":
			return "active"
		case "no_payment_required":
			return "trialing"
		default:
			return "incomplete"
		}
	}
}

// ensureActiveSubscriptionEndDate guarantees that webhook-driven active and
// trialing subscriptions always carry a bounded end date.
func ensureActiveSubscriptionEndDate(sub *Subscription, anchor time.Time) {
	if anchor.IsZero() {
		anchor = sub.UpdatedAt
	}
	if anchor.IsZero() {
		anchor = time.Now().UTC()
	}
	switch strings.ToLower(strings.TrimSpace(sub.Status)) {
	case "active":
		if sub.CurrentPeriodEnd.IsZero() {
			sub.CurrentPeriodEnd = anchor.Add(provisionalCheckoutGrace)
		}
	case "trialing":
		if sub.TrialEnd.IsZero() && !sub.CurrentPeriodEnd.IsZero() {
			sub.TrialEnd = sub.CurrentPeriodEnd
		}
		if sub.TrialEnd.IsZero() {
			sub.TrialEnd = anchor.Add(provisionalCheckoutGrace)
		}
	}
}

type stripeSubscriptionObject struct {
	ID                string            `json:"id"`
	Customer          string            `json:"customer"`
	Status            string            `json:"status"`
	CancelAtPeriodEnd bool              `json:"cancel_at_period_end"`
	CurrentPeriodEnd  int64             `json:"current_period_end"`
	TrialEnd          int64             `json:"trial_end"`
	Metadata          map[string]string `json:"metadata"`
	Items             struct {
		Data []struct {
			Price struct {
				ID        string `json:"id"`
				LookupKey string `json:"lookup_key"`
				Nickname  string `json:"nickname"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

type stripeCheckoutSessionObject struct {
	Customer          string            `json:"customer"`
	Subscription      string            `json:"subscription"`
	ClientReferenceID string            `json:"client_reference_id"`
	PaymentStatus     string            `json:"payment_status"`
	Metadata          map[string]string `json:"metadata"`
}

type stripeInvoiceObject struct {
	Customer     string `json:"customer"`
	Subscription string `json:"subscription"`
}

func handleStripeWebhook(cfg Config, store *Store, mu *sync.Mutex) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		if !cfg.Billing {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "billing is disabled")
			return
		}
		secret := strings.TrimSpace(cfg.StripeWebhookSecret)
		if secret == "" {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "stripe webhook secret is not configured")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeErrorJSON(w, ErrorReasonPayloadTooLarge, "webhook body is too large")
				return
			}
			writeErrorJSON(w, ErrorReasonInvalidArgument, "webhook body is invalid")
			return
		}
		now := time.Now().UTC()
		if !validStripeSignature(r.Header.Get(stripeSignatureHeader), body, secret, now) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "stripe signature is invalid")
			return
		}
		var event stripeEvent
		if err := json.Unmarshal(body, &event); err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "stripe event is invalid")
			return
		}
		// Replay dedupe MUST be atomic with apply: Stripe retries until it gets a 2xx.
		// Outbound HTTP lookups release mu with a bounded timeout and re-check the
		// event id and stored subscription row after re-acquiring mu so a slow
		// upstream response never stalls unrelated webhooks.
		mu.Lock()
		defer mu.Unlock()
		const maxWebhookAttempts = 3
		for attempt := 0; attempt < maxWebhookAttempts; attempt++ {
			seen, err := store.HasWebhookEvent("stripe", event.ID)
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "webhook dedupe failed")
				return
			}
			if seen {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			err = applyStripeEventLocked(r.Context(), cfg, store, mu, event, now, cfg.Metrics)
			if errors.Is(err, errWebhookStateChanged) {
				continue
			}
			if errors.Is(err, errWebhookAlreadySeen) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if err != nil {
				if errors.Is(err, errBillingUpstream) {
					writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotBought, "webhook lookup failed"))
					return
				}
				writeErrorJSON(w, ErrorReasonInvalidArgument, err.Error())
				return
			}
			if _, err := store.RecordWebhookEventOnce("stripe", event.ID, now); err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "webhook record failed")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeErrorJSON(w, ErrorReasonUpstreamUnavailable, "webhook state changed concurrently; retry")
	}
}

// handleProviderWebhook is the provider-neutral webhook endpoint (used by PayPal;
// Stripe keeps its dedicated handler). It authenticates via the provider's own
// scheme, dedupes replays by event id, and applies the mapped subscription
// mutation. A verify failure is 403; a mapping/apply failure is 400.
func handleProviderWebhook(cfg Config, store *Store, providerName string, mu *sync.Mutex) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		if !cfg.Billing {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "billing is disabled")
			return
		}
		provider, ok := paymentProvider(providerName)
		if !ok || !provider.Configured(cfg) {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "payment provider is not configured")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeErrorJSON(w, ErrorReasonPayloadTooLarge, "webhook body is too large")
				return
			}
			writeErrorJSON(w, ErrorReasonInvalidArgument, "webhook body is invalid")
			return
		}
		now := time.Now().UTC()
		ev, err := provider.VerifyWebhook(r.Context(), cfg, r.Header, body, now)
		if err != nil {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "webhook signature is invalid")
			return
		}
		// Atomic check-apply-record under the shared webhook lock; PayPal HTTP
		// lookups release mu with a bounded timeout and re-check state on re-lock.
		mu.Lock()
		defer mu.Unlock()
		const maxWebhookAttempts = 3
		for attempt := 0; attempt < maxWebhookAttempts; attempt++ {
			seen, err := store.HasWebhookEvent(provider.Name(), ev.ID)
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "webhook dedupe failed")
				return
			}
			if seen {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if provider.Name() == "paypal" {
				err = applyPayPalWebhookLocked(r.Context(), cfg, store, mu, ev, now, cfg.Metrics)
			} else {
				err = provider.ApplyWebhook(r.Context(), cfg, store, ev, now, cfg.Metrics)
			}
			if errors.Is(err, errWebhookStateChanged) {
				continue
			}
			if errors.Is(err, errWebhookAlreadySeen) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if err != nil {
				if errors.Is(err, errBillingUpstream) {
					writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotBought, "webhook lookup failed"))
					return
				}
				writeErrorJSON(w, ErrorReasonInvalidArgument, err.Error())
				return
			}
			if _, err := store.RecordWebhookEventOnce(provider.Name(), ev.ID, now); err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "webhook record failed")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeErrorJSON(w, ErrorReasonUpstreamUnavailable, "webhook state changed concurrently; retry")
	}
}

func validStripeSignature(header string, body []byte, secret string, now time.Time) bool {
	var timestamp, signature string
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch key {
		case "t":
			timestamp = strings.TrimSpace(value)
		case "v1":
			signature = strings.TrimSpace(value)
		}
	}
	if timestamp == "" || signature == "" {
		return false
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	eventTime := time.Unix(ts, 0).UTC()
	if now.Sub(eventTime) > 5*time.Minute || eventTime.Sub(now) > 5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%s.", timestamp)
	_, _ = mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}

var (
	errWebhookStateChanged = errors.New("webhook subscription state changed while unlocked")
	errWebhookAlreadySeen  = errors.New("webhook event already recorded while unlocked")
	webhookLookupTimeout   = 5 * time.Second
)

func subscriptionSnapshotEqual(a, b Subscription) bool {
	return a.UserID == b.UserID &&
		a.Provider == b.Provider &&
		a.ProviderCustomer == b.ProviderCustomer &&
		a.ProviderSubscription == b.ProviderSubscription &&
		a.Status == b.Status &&
		a.Plan == b.Plan &&
		a.CurrentPeriodEnd.Equal(b.CurrentPeriodEnd) &&
		a.TrialEnd.Equal(b.TrialEnd) &&
		a.LastEventAt.Equal(b.LastEventAt)
}

func subscriptionEffectiveEnd(sub Subscription) time.Time {
	return maxTime(sub.CurrentPeriodEnd, sub.TrialEnd)
}

// callWithWebhookUnlock runs an outbound provider HTTP lookup without holding mu,
// using a bounded timeout, then re-acquires mu and verifies that neither the
// webhook event nor the user's stored subscription changed while unlocked.
func callWithWebhookUnlock(ctx context.Context, mu *sync.Mutex, store *Store, providerName, eventID, userID string, hadBefore bool, before Subscription, fn func(context.Context) error) error {
	if mu == nil {
		lookupCtx, cancel := context.WithTimeout(ctx, webhookLookupTimeout)
		defer cancel()
		return fn(lookupCtx)
	}
	mu.Unlock()
	lookupCtx, cancel := context.WithTimeout(ctx, webhookLookupTimeout)
	lookupErr := fn(lookupCtx)
	cancel()
	mu.Lock()
	if lookupErr != nil {
		return lookupErr
	}
	seen, err := store.HasWebhookEvent(providerName, eventID)
	if err != nil {
		return err
	}
	if seen {
		return errWebhookAlreadySeen
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	after, hadAfter, err := store.GetSubscription(userID)
	if err != nil {
		return err
	}
	if hadAfter != hadBefore || (hadAfter && !subscriptionSnapshotEqual(before, after)) {
		return errWebhookStateChanged
	}
	return nil
}

func applyStripeEvent(store *Store, event stripeEvent, now time.Time, metrics *Metrics) error {
	return applyStripeEventWithConfig(context.Background(), Config{}, store, event, now, metrics)
}

func applyStripeEventWithConfig(ctx context.Context, cfg Config, store *Store, event stripeEvent, now time.Time, metrics *Metrics) error {
	return applyStripeEventLocked(ctx, cfg, store, nil, event, now, metrics)
}

// subscriptionInUse reports whether status represents an ongoing subscription
// rather than one that has ended.
func subscriptionInUse(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active", "trialing", "past_due":
		return true
	default:
		return false
	}
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func stripeGetSubscription(ctx context.Context, cfg Config, subID string) (stripeSubscriptionObject, error) {
	if !validPayPalResourceID(subID) {
		return stripeSubscriptionObject{}, fmt.Errorf("stripe subscription id %q is invalid", subID)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.StripeAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.stripe.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/subscriptions/"+subID, nil)
	if err != nil {
		return stripeSubscriptionObject{}, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.StripeSecretKey))
	resp, err := stripeHTTPClient.Do(req)
	if err != nil {
		return stripeSubscriptionObject{}, fmt.Errorf("%w: %w", errBillingUpstream, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return stripeSubscriptionObject{}, fmt.Errorf("%w: stripe status %d: %s", errBillingUpstream, resp.StatusCode, stripeErrorMessage(data))
	}
	var out stripeSubscriptionObject
	if err := json.Unmarshal(data, &out); err != nil {
		return stripeSubscriptionObject{}, fmt.Errorf("%w: %w", errBillingUpstream, err)
	}
	return out, nil
}

func stripeListCustomerSubscriptions(ctx context.Context, cfg Config, customerID string) ([]stripeSubscriptionObject, error) {
	customerID = strings.TrimSpace(customerID)
	if !validPayPalResourceID(customerID) {
		return nil, fmt.Errorf("stripe customer id %q is invalid", customerID)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.StripeAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.stripe.com/v1"
	}
	endpoint := baseURL + "/subscriptions?customer=" + url.QueryEscape(customerID) + "&status=all&limit=10"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.StripeSecretKey))
	resp, err := stripeHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBillingUpstream, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: stripe status %d: %s", errBillingUpstream, resp.StatusCode, stripeErrorMessage(data))
	}
	var out struct {
		Data []stripeSubscriptionObject `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: %w", errBillingUpstream, err)
	}
	return out.Data, nil
}

// pickBestRunningStripeSubscription chooses the best remaining in-use Stripe
// subscription for a customer other than excludeID, preferring one that is not
// set to cancel at period end and breaking ties by latest period/trial end.
func pickBestRunningStripeSubscription(subs []stripeSubscriptionObject, excludeID string) (stripeSubscriptionObject, bool) {
	var best stripeSubscriptionObject
	found := false
	for _, s := range subs {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.ID) == strings.TrimSpace(excludeID) {
			continue
		}
		if !subscriptionInUse(s.Status) {
			continue
		}
		if !found {
			best = s
			found = true
			continue
		}
		if best.CancelAtPeriodEnd && !s.CancelAtPeriodEnd {
			best = s
			continue
		}
		if best.CancelAtPeriodEnd == s.CancelAtPeriodEnd {
			bestEnd := maxTime(unixTime(best.CurrentPeriodEnd), unixTime(best.TrialEnd))
			candEnd := maxTime(unixTime(s.CurrentPeriodEnd), unixTime(s.TrialEnd))
			if candEnd.After(bestEnd) {
				best = s
			}
		}
	}
	return best, found
}

func stripeSubscriptionFromObject(sub stripeSubscriptionObject, fallback Subscription, now, eventTime time.Time) Subscription {
	status := strings.TrimSpace(sub.Status)
	if status == "" {
		status = fallback.Status
	}
	customer := strings.TrimSpace(sub.Customer)
	if customer == "" {
		customer = fallback.ProviderCustomer
	}
	subID := strings.TrimSpace(sub.ID)
	if subID == "" {
		subID = fallback.ProviderSubscription
	}
	plan := stripeSubscriptionPlan(sub)
	if plan == "unknown" && strings.TrimSpace(fallback.Plan) != "" {
		plan = fallback.Plan
	}
	return Subscription{
		UserID:               fallback.UserID,
		Provider:             "stripe",
		ProviderCustomer:     customer,
		ProviderSubscription: subID,
		Status:               status,
		Plan:                 plan,
		CurrentPeriodEnd:     unixTime(sub.CurrentPeriodEnd),
		TrialEnd:             unixTime(sub.TrialEnd),
		UpdatedAt:            now,
		LastEventAt:          eventTime,
	}
}

// resolveDifferentStripeSubscriptionLocked decides whether a Stripe webhook for a
// different subscription id than the user's stored row should replace it.
// An in-use subscription wins over an ended one; a running paid Stripe
// subscription replaces a manual comp row and reconciles with PayPal rows; when
// two Stripe subscriptions are both running, non-canceling beats canceling.
func resolveDifferentStripeSubscriptionLocked(ctx context.Context, cfg Config, store *Store, mu *sync.Mutex, eventID string, stored, incoming Subscription, eventTime, now time.Time) (Subscription, bool, error) {
	storedInUse := subscriptionInUse(stored.Status)
	incomingInUse := subscriptionInUse(incoming.Status)
	stripeConfigured := (stripeProvider{}).Configured(cfg)

	// A running paid Stripe subscription always replaces a manual (comp) row so
	// the paying customer gets their Stripe customer id and billing portal access.
	if strings.EqualFold(strings.TrimSpace(stored.Provider), manualProvider) {
		if !incomingInUse {
			return Subscription{}, false, nil
		}
		if stripeConfigured {
			var obj stripeSubscriptionObject
			if err := callWithWebhookUnlock(ctx, mu, store, "stripe", eventID, stored.UserID, true, stored, func(lctx context.Context) error {
				var err error
				obj, err = stripeGetSubscription(lctx, cfg, incoming.ProviderSubscription)
				return err
			}); err != nil {
				return Subscription{}, false, err
			}
			freshIncoming := stripeSubscriptionFromObject(obj, incoming, now, maxTime(stored.LastEventAt, eventTime))
			if !subscriptionInUse(freshIncoming.Status) {
				return Subscription{}, false, nil
			}
			return freshIncoming, true, nil
		}
		return incoming, true, nil
	}

	// Cross-provider reconciliation: stored PayPal row vs incoming Stripe webhook.
	if strings.EqualFold(strings.TrimSpace(stored.Provider), "paypal") {
		if !incomingInUse {
			if storedInUse || subscriptionEventIsStale(stored, true, eventTime) {
				return Subscription{}, false, nil
			}
			return incoming, true, nil
		}
		paypalConfigured := (paypalProvider{}).Configured(cfg) && strings.TrimSpace(stored.ProviderSubscription) != ""
		var (
			stripeObj    stripeSubscriptionObject
			haveStripe   bool
			paypalDetail paypalSubscriptionDetails
			havePayPal   bool
		)
		if stripeConfigured || paypalConfigured {
			if err := callWithWebhookUnlock(ctx, mu, store, "stripe", eventID, stored.UserID, true, stored, func(lctx context.Context) error {
				if stripeConfigured {
					var err error
					stripeObj, err = stripeGetSubscription(lctx, cfg, incoming.ProviderSubscription)
					if err != nil {
						return err
					}
					haveStripe = true
				}
				if paypalConfigured {
					var err error
					paypalDetail, err = paypalGetSubscription(lctx, cfg, stored.ProviderSubscription)
					if err != nil {
						return err
					}
					havePayPal = true
				}
				return nil
			}); err != nil {
				return Subscription{}, false, err
			}
		}
		resolvedIncoming := incoming
		if haveStripe {
			resolvedIncoming = stripeSubscriptionFromObject(stripeObj, incoming, now, maxTime(stored.LastEventAt, eventTime))
		}
		if !subscriptionInUse(resolvedIncoming.Status) {
			return Subscription{}, false, nil
		}
		ppStillActive := storedInUse
		storedEnd := subscriptionEffectiveEnd(stored)
		if havePayPal {
			ppStillActive = strings.EqualFold(strings.TrimSpace(paypalDetail.Status), "ACTIVE")
			if fetchedEnd := paypalTime(paypalDetail.BillingInfo.NextBillingTime, time.Time{}); !fetchedEnd.IsZero() {
				storedEnd = fetchedEnd
			}
		}
		if !ppStillActive {
			return resolvedIncoming, true, nil
		}
		slog.Warn("multiple active subscriptions across providers",
			"user_id", stored.UserID,
			"stored_provider", stored.Provider,
			"stored_subscription", stored.ProviderSubscription,
			"incoming_provider", resolvedIncoming.Provider,
			"incoming_subscription", resolvedIncoming.ProviderSubscription,
		)
		incomingEnd := subscriptionEffectiveEnd(resolvedIncoming)
		if !storedEnd.IsZero() && (incomingEnd.IsZero() || storedEnd.After(incomingEnd)) {
			return Subscription{}, false, nil
		}
		return resolvedIncoming, true, nil
	}

	// Fast unambiguous path: stored Stripe subscription is in use and the incoming
	// event is an older (or same-instant) ended event for another subscription.
	if storedInUse && !incomingInUse && !eventTime.After(stored.LastEventAt) {
		return Subscription{}, false, nil
	}

	if stripeConfigured && (storedInUse || incomingInUse) {
		var (
			storedObj       stripeSubscriptionObject
			haveStoredObj   bool
			incomingObj     stripeSubscriptionObject
			haveIncomingObj bool
		)
		if err := callWithWebhookUnlock(ctx, mu, store, "stripe", eventID, stored.UserID, true, stored, func(lctx context.Context) error {
			storedActuallyInUse := storedInUse
			storedCanceling := false
			if storedInUse && stored.Provider == "stripe" && strings.TrimSpace(stored.ProviderSubscription) != "" {
				obj, err := stripeGetSubscription(lctx, cfg, stored.ProviderSubscription)
				if err != nil {
					return err
				}
				storedObj = obj
				haveStoredObj = true
				storedActuallyInUse = subscriptionInUse(obj.Status)
				storedCanceling = obj.CancelAtPeriodEnd
			}
			// Keep stored without querying incoming when stored is running and not
			// scheduled to cancel at period end.
			if storedActuallyInUse && (!storedCanceling || !incomingInUse) {
				return nil
			}
			obj, err := stripeGetSubscription(lctx, cfg, incoming.ProviderSubscription)
			if err != nil {
				return err
			}
			incomingObj = obj
			haveIncomingObj = true
			return nil
		}); err != nil {
			return Subscription{}, false, err
		}

		storedActuallyInUse := storedInUse
		var freshStored Subscription
		if haveStoredObj {
			freshStored = stripeSubscriptionFromObject(storedObj, stored, now, maxTime(stored.LastEventAt, eventTime))
			storedActuallyInUse = subscriptionInUse(freshStored.Status)
		}
		if storedActuallyInUse {
			// Tiebreaker between two running Stripe subscriptions: non-canceling beats canceling.
			if haveStoredObj && storedObj.CancelAtPeriodEnd && haveIncomingObj &&
				subscriptionInUse(incomingObj.Status) && !incomingObj.CancelAtPeriodEnd {
				return stripeSubscriptionFromObject(incomingObj, incoming, now, maxTime(stored.LastEventAt, eventTime)), true, nil
			}
			return Subscription{}, false, nil
		}
		if haveIncomingObj {
			freshIncoming := stripeSubscriptionFromObject(incomingObj, incoming, now, maxTime(stored.LastEventAt, eventTime))
			if subscriptionInUse(freshIncoming.Status) {
				return freshIncoming, true, nil
			}
			if storedInUse && haveStoredObj {
				if eventTime.After(stored.LastEventAt) {
					return freshIncoming, true, nil
				}
				return freshStored, true, nil
			}
			if eventTime.After(stored.LastEventAt) {
				return freshIncoming, true, nil
			}
		}
		return Subscription{}, false, nil
	}

	// Webhook-only fallback when Stripe API credentials are not configured:
	// an ended event of another subscription never overwrites one in use.
	if storedInUse && !incomingInUse {
		return Subscription{}, false, nil
	}
	if subscriptionEventIsStale(stored, true, eventTime) {
		return Subscription{}, false, nil
	}
	return incoming, true, nil
}

func applyStripeEventLocked(ctx context.Context, cfg Config, store *Store, mu *sync.Mutex, event stripeEvent, now time.Time, metrics *Metrics) error {
	eventType := strings.TrimSpace(event.Type)
	switch eventType {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed":
		var session stripeCheckoutSessionObject
		if err := json.Unmarshal(event.Data.Object, &session); err != nil {
			return fmt.Errorf("stripe checkout session is invalid")
		}
		userID := metadataValue(session.Metadata, "user_id", "cashflux_user_id")
		if userID == "" {
			userID = strings.TrimSpace(session.ClientReferenceID)
		}
		if userID == "" || strings.TrimSpace(session.Customer) == "" || strings.TrimSpace(session.Subscription) == "" {
			return fmt.Errorf("stripe checkout session is missing subscription identity")
		}
		eventTime := unixTime(event.Created)
		status := checkoutSessionSubscriptionStatus(eventType, session)
		next := Subscription{
			UserID:               userID,
			Provider:             "stripe",
			ProviderCustomer:     strings.TrimSpace(session.Customer),
			ProviderSubscription: strings.TrimSpace(session.Subscription),
			Status:               status,
			Plan:                 metadataValueDefault(session.Metadata, "unknown", "plan", "price"),
			UpdatedAt:            now,
			LastEventAt:          eventTime,
		}
		previous, hadPrevious, err := store.GetSubscription(userID)
		if err != nil {
			return err
		}
		if hadPrevious {
			if previous.Provider == "stripe" && previous.ProviderSubscription == next.ProviderSubscription {
				switch eventType {
				case "checkout.session.completed":
					// The session says who subscribed. How the subscription stands is in its own events, which can
					// come first, and one of them is here already.
					observeBillingTransition(metrics, event.Type, Subscription{}, previous)
					return nil
				case "checkout.session.async_payment_succeeded":
					if subscriptionEventIsStale(previous, true, eventTime) || previous.Status != "incomplete" {
						return nil
					}
				case "checkout.session.async_payment_failed":
					if subscriptionEventIsStale(previous, true, eventTime) || (previous.Status != "incomplete" && !isProvisionalCheckoutSubscription(previous)) {
						return nil
					}
				}
				if (next.Status == "active" || next.Status == "trialing") && (stripeProvider{}).Configured(cfg) {
					var obj stripeSubscriptionObject
					if err := callWithWebhookUnlock(ctx, mu, store, "stripe", event.ID, userID, true, previous, func(lctx context.Context) error {
						var err error
						obj, err = stripeGetSubscription(lctx, cfg, next.ProviderSubscription)
						return err
					}); err != nil {
						return err
					}
					next = stripeSubscriptionFromObject(obj, next, now, eventTime)
				}
			} else {
				chosen, write, err := resolveDifferentStripeSubscriptionLocked(ctx, cfg, store, mu, event.ID, previous, next, eventTime, now)
				if err != nil {
					return err
				}
				if !write {
					return nil
				}
				next = chosen
			}
		} else if (next.Status == "active" || next.Status == "trialing") && (stripeProvider{}).Configured(cfg) {
			var obj stripeSubscriptionObject
			if err := callWithWebhookUnlock(ctx, mu, store, "stripe", event.ID, userID, false, Subscription{}, func(lctx context.Context) error {
				var err error
				obj, err = stripeGetSubscription(lctx, cfg, next.ProviderSubscription)
				return err
			}); err != nil {
				return err
			}
			next = stripeSubscriptionFromObject(obj, next, now, eventTime)
		}
		ensureActiveSubscriptionEndDate(&next, eventTime)
		if err := store.PutSubscription(next); err != nil {
			return err
		}
		observeBillingTransition(metrics, event.Type, previous, next)
		return nil
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		var sub stripeSubscriptionObject
		if err := json.Unmarshal(event.Data.Object, &sub); err != nil {
			return fmt.Errorf("stripe subscription is invalid")
		}
		if eventType == "customer.subscription.deleted" {
			sub.Status = "canceled"
		}
		eventTime := unixTime(event.Created)
		next, err := stripeSubscriptionRecord(store, sub, now)
		if err != nil {
			return err
		}
		next.Provider = "stripe"
		next.LastEventAt = eventTime
		previous, hadPrevious, err := store.GetSubscription(next.UserID)
		if err != nil {
			return err
		}
		if hadPrevious {
			if previous.Provider == "stripe" && previous.ProviderSubscription == next.ProviderSubscription {
				if subscriptionEventIsStale(previous, true, eventTime) && !fillsInCheckout(previous, sub) {
					return nil
				}
			} else {
				chosen, write, err := resolveDifferentStripeSubscriptionLocked(ctx, cfg, store, mu, event.ID, previous, next, eventTime, now)
				if err != nil {
					return err
				}
				if !write {
					return nil
				}
				next = chosen
			}
		}
		// If the stored Stripe subscription is ending and Stripe API credentials are
		// configured, check whether the customer still has another running
		// subscription so access does not drop until its next renewal event.
		if !subscriptionInUse(next.Status) && (stripeProvider{}).Configured(cfg) && strings.TrimSpace(next.ProviderCustomer) != "" {
			var subs []stripeSubscriptionObject
			if err := callWithWebhookUnlock(ctx, mu, store, "stripe", event.ID, next.UserID, hadPrevious, previous, func(lctx context.Context) error {
				var err error
				subs, err = stripeListCustomerSubscriptions(lctx, cfg, next.ProviderCustomer)
				return err
			}); err != nil {
				return err
			}
			if best, ok := pickBestRunningStripeSubscription(subs, next.ProviderSubscription); ok {
				next = stripeSubscriptionFromObject(best, next, now, maxTime(previous.LastEventAt, eventTime))
			}
		}
		ensureActiveSubscriptionEndDate(&next, eventTime)
		if err := store.PutSubscription(next); err != nil {
			return err
		}
		observeBillingTransition(metrics, event.Type, previous, next)
		return nil
	case "invoice.payment_failed":
		var invoice stripeInvoiceObject
		if err := json.Unmarshal(event.Data.Object, &invoice); err != nil {
			return fmt.Errorf("stripe invoice is invalid")
		}
		existing, ok, err := store.GetSubscriptionByProviderID("stripe", invoice.Subscription)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("stripe invoice subscription is unknown")
		}
		eventTime := unixTime(event.Created)
		if subscriptionEventIsStale(existing, true, eventTime) {
			return nil
		}
		previous := existing
		existing.Status = "past_due"
		existing.UpdatedAt = now
		existing.LastEventAt = eventTime
		if strings.TrimSpace(invoice.Customer) != "" {
			existing.ProviderCustomer = invoice.Customer
		}
		if err := store.PutSubscription(existing); err != nil {
			return err
		}
		observeBillingTransition(metrics, event.Type, previous, existing)
		return nil
	default:
		return nil
	}
}

func stripeSubscriptionRecord(store *Store, sub stripeSubscriptionObject, now time.Time) (Subscription, error) {
	userID := metadataValue(sub.Metadata, "user_id", "cashflux_user_id")
	if userID == "" {
		if existing, ok, err := store.GetSubscriptionByProviderID("stripe", sub.ID); err != nil {
			return Subscription{}, err
		} else if ok {
			userID = existing.UserID
		}
	}
	if userID == "" || strings.TrimSpace(sub.Customer) == "" || strings.TrimSpace(sub.ID) == "" ||
		strings.TrimSpace(sub.Status) == "" {
		return Subscription{}, fmt.Errorf("stripe subscription is missing required fields")
	}
	status := strings.TrimSpace(sub.Status)
	return Subscription{
		UserID:               userID,
		ProviderCustomer:     sub.Customer,
		ProviderSubscription: sub.ID,
		Status:               status,
		Plan:                 stripeSubscriptionPlan(sub),
		CurrentPeriodEnd:     unixTime(sub.CurrentPeriodEnd),
		TrialEnd:             unixTime(sub.TrialEnd),
		UpdatedAt:            now,
	}, nil
}

func stripeSubscriptionPlan(sub stripeSubscriptionObject) string {
	if plan := metadataValue(sub.Metadata, "plan", "price"); plan != "" {
		return plan
	}
	if len(sub.Items.Data) == 0 {
		return "unknown"
	}
	price := sub.Items.Data[0].Price
	for _, value := range []string{price.LookupKey, price.Nickname, price.ID} {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return "unknown"
}

func observeBillingTransition(metrics *Metrics, eventType string, previous, next Subscription) {
	if metrics == nil {
		return
	}
	plan := strings.TrimSpace(next.Plan)
	if plan == "" {
		plan = previous.Plan
	}
	status := strings.TrimSpace(next.Status)
	switch strings.TrimSpace(eventType) {
	case "checkout.session.completed":
		metrics.ObserveBillingEvent("signup", plan, status)
		if status == "trialing" {
			metrics.ObserveBillingEvent("trial_start", plan, status)
		}
	case "checkout.session.async_payment_succeeded":
		if !billableSubscriptionStatus(previous.Status) && billableSubscriptionStatus(next.Status) {
			metrics.ObserveBillingEvent("conversion", plan, status)
		}
	case "checkout.session.async_payment_failed":
		metrics.ObserveBillingEvent("payment_failed", plan, status)
	case "customer.subscription.updated":
		if !billableSubscriptionStatus(previous.Status) && billableSubscriptionStatus(next.Status) {
			metrics.ObserveBillingEvent("conversion", plan, status)
		}
	case "customer.subscription.deleted":
		metrics.ObserveBillingEvent("cancellation", plan, status)
	case "invoice.payment_failed":
		metrics.ObserveBillingEvent("payment_failed", plan, status)
	}
}

func billableSubscriptionStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "active", "past_due":
		return true
	default:
		return false
	}
}

func metadataValue(metadata map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(metadata[key]); value != "" {
			return value
		}
	}
	return ""
}

func metadataValueDefault(metadata map[string]string, fallback string, keys ...string) string {
	if value := metadataValue(metadata, keys...); value != "" {
		return value
	}
	return fallback
}

func unixTime(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}
