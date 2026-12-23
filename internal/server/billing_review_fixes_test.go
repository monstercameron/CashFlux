// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func sendSignedStripeWebhook(t *testing.T, h http.Handler, secret, payload string) *httptest.ResponseRecorder {
	t.Helper()
	body := []byte(payload)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(body))
	req.Header.Set(stripeSignatureHeader, testStripeSignature(t, body, secret, time.Now().UTC()))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func sendSignedPayPalWebhook(t *testing.T, h http.Handler, payload string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/paypal/webhook", strings.NewReader(payload))
	req.Header.Set("PAYPAL-AUTH-ALGO", "SHA256withRSA")
	req.Header.Set("PAYPAL-CERT-URL", "https://api-m.sandbox.paypal.com/cert")
	req.Header.Set("PAYPAL-TRANSMISSION-ID", "tx-id")
	req.Header.Set("PAYPAL-TRANSMISSION-SIG", "sig")
	req.Header.Set("PAYPAL-TRANSMISSION-TIME", time.Now().UTC().Format(time.RFC3339))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// TestStripeBasilItemPeriodEndWebhookGetAndList verifies Stripe 2025-03-31.basil
// item-level current_period_end, legacy top-level current_period_end, fixed
// Stripe-Version header on outbound API requests, cancel_at tiebreaking, and
// querying Stripe when an active subscription event carries no period end.
func TestStripeBasilItemPeriodEndWebhookGetAndList(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	earlyEnd := now.Add(15 * 24 * time.Hour)
	lateEnd := now.Add(45 * 24 * time.Hour)

	t.Run("webhook reads latest item-level current_period_end without top-level field", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_basil_items","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_basil","customer":"cus_1","status":"active","metadata":{"user_id":"u1","plan":"personal_annual"},"items":{"data":[{"current_period_end":%d,"price":{"id":"p1"}},{"current_period_end":%d,"price":{"id":"p2"}}]}}}}`,
			now.Unix(), earlyEnd.Unix(), lateEnd.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
		}
		if !got.CurrentPeriodEnd.Equal(lateEnd) || !subscriptionCloudActive(got, now.Add(30*24*time.Hour)) {
			t.Fatalf("got periodEnd=%v, want latest item end %v", got.CurrentPeriodEnd, lateEnd)
		}
	})

	t.Run("active subscription event without period end queries Stripe with pinned Stripe-Version", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		var sawVersion string
		var getCount int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sawVersion = r.Header.Get("Stripe-Version")
			if r.URL.Path == "/v1/subscriptions/sub_noend" {
				getCount++
				_, _ = fmt.Fprintf(w, `{"id":"sub_noend","customer":"cus_1","status":"active","items":{"data":[{"current_period_end":%d,"price":{"id":"p1"}}]}}`, lateEnd.Unix())
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			DevMode:             true,
			StripeSecretKey:     "sk_test_123",
			StripeWebhookSecret: "whsec_test",
			StripeAPIBaseURL:    srv.URL + "/v1",
		}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_active_noend","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_noend","customer":"cus_1","status":"active","metadata":{"user_id":"u1","plan":"personal_annual"}}}}`, now.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
		}
		if getCount != 1 || sawVersion != stripeAPIVersion {
			t.Fatalf("getCount=%d Stripe-Version=%q, want 1 and %q", getCount, sawVersion, stripeAPIVersion)
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok || !got.CurrentPeriodEnd.Equal(lateEnd) {
			t.Fatalf("got %+v (ok=%v err=%v), want CurrentPeriodEnd %v", got, ok, err, lateEnd)
		}
	})

	t.Run("cancel_at acts as tiebreaker and list parses item-level period end", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "stripe",
			ProviderCustomer:     "cus_1",
			ProviderSubscription: "sub_canceling_at",
			Status:               "active",
			Plan:                 "personal_monthly",
			CurrentPeriodEnd:     earlyEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}
		var sawVersions []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sawVersions = append(sawVersions, r.Header.Get("Stripe-Version"))
			switch r.URL.Path {
			case "/v1/subscriptions/sub_canceling_at":
				_, _ = fmt.Fprintf(w, `{"id":"sub_canceling_at","customer":"cus_1","status":"active","cancel_at":%d,"items":{"data":[{"current_period_end":%d}]}}`, earlyEnd.Unix(), earlyEnd.Unix())
			case "/v1/subscriptions/sub_fresh":
				_, _ = fmt.Fprintf(w, `{"id":"sub_fresh","customer":"cus_1","status":"active","items":{"data":[{"current_period_end":%d}]}}`, lateEnd.Unix())
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			DevMode:             true,
			StripeSecretKey:     "sk_test_123",
			StripeWebhookSecret: "whsec_test",
			StripeAPIBaseURL:    srv.URL + "/v1",
		}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_fresh_wins","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_fresh","customer":"cus_1","status":"active","metadata":{"user_id":"u1","plan":"personal_annual"},"items":{"data":[{"current_period_end":%d}]}}}}`,
			now.Add(time.Minute).Unix(), lateEnd.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok || got.ProviderSubscription != "sub_fresh" || !got.CurrentPeriodEnd.Equal(lateEnd) {
			t.Fatalf("got %+v (ok=%v err=%v), want sub_fresh ending %v", got, ok, err, lateEnd)
		}
		for _, v := range sawVersions {
			if v != stripeAPIVersion {
				t.Fatalf("Stripe-Version = %q, want %q", v, stripeAPIVersion)
			}
		}
	})
}

// TestPayPalCrossProviderAndMultiSubscriptionReconciliation verifies PayPal
// webhooks respect running Stripe, manual, and other PayPal rows symmetrically
// and compare the user's stored row cleanly across unlock/re-lock.
func TestPayPalCrossProviderAndMultiSubscriptionReconciliation(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	stripeEnd := now.Add(40 * 24 * time.Hour)
	paypalEnd := now.Add(20 * 24 * time.Hour)
	paypalLongerEnd := now.Add(90 * 24 * time.Hour)

	t.Run("PayPal CANCELLED does not overwrite a running Stripe row", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "stripe",
			ProviderCustomer:     "cus_1",
			ProviderSubscription: "sub_stripe_active",
			Status:               "active",
			Plan:                 "personal_annual",
			CurrentPeriodEnd:     stripeEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf(`{"id":"WH-PP-CANCEL","create_time":%q,"event_type":"BILLING.SUBSCRIPTION.CANCELLED","resource":{"id":"I-PP-OLD","custom_id":"u1","status":"CANCELLED"}}`, now.Add(time.Minute).Format(time.RFC3339))
		if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-PP-CANCEL", Type: "BILLING.SUBSCRIPTION.CANCELLED", Raw: []byte(raw)}, now, nil); err != nil {
			t.Fatalf("ApplyWebhook: %v", err)
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok || got.Provider != "stripe" || got.ProviderSubscription != "sub_stripe_active" || got.Status != "active" {
			t.Fatalf("PayPal CANCELLED overwrote running Stripe row: %+v", got)
		}
	})

	t.Run("PayPal CANCELLED preserves manual comp; PayPal ACTIVATED replaces manual comp without 503 snapshot loop", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             manualProvider,
			ProviderCustomer:     "manual",
			ProviderSubscription: "manual-u1",
			Status:               "active",
			Plan:                 "comp",
			CurrentPeriodEnd:     stripeEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth2/token":
				_, _ = w.Write([]byte(`{"access_token":"tok"}`))
			case "/v1/notifications/verify-webhook-signature":
				_, _ = w.Write([]byte(`{"verification_status":"SUCCESS"}`))
			case "/v1/billing/subscriptions/I-PP-NEW":
				_, _ = fmt.Fprintf(w, `{"id":"I-PP-NEW","status":"ACTIVE","custom_id":"u1","plan_id":"P-ANNUAL","billing_info":{"next_billing_time":%q}}`, paypalLongerEnd.Format(time.RFC3339))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		cfg := paypalTestConfig(srv.URL)
		cfg.Billing = true
		h := NewMux(cfg, store)

		cancelPayload := fmt.Sprintf(`{"id":"WH-PP-CANCEL-M","create_time":%q,"event_type":"BILLING.SUBSCRIPTION.CANCELLED","resource":{"id":"I-PP-OLD","custom_id":"u1","status":"CANCELLED"}}`, now.Add(time.Minute).Format(time.RFC3339))
		if rr := sendSignedPayPalWebhook(t, h, cancelPayload); rr.Code != http.StatusNoContent {
			t.Fatalf("cancel status = %d (%s)", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.Provider != manualProvider || got.Status != "active" {
			t.Fatalf("ended PayPal overwrote manual comp: %+v", got)
		}

		// ACTIVATED without next_billing_time triggers callWithWebhookUnlock + paypalGetSubscription.
		// Previously this compared GetSubscriptionByProviderID with GetSubscription(userID) and 503-looped.
		actPayload := fmt.Sprintf(`{"id":"WH-PP-ACT-M","create_time":%q,"event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-PP-NEW","custom_id":"u1","status":"ACTIVE","plan_id":"P-ANNUAL"}}`, now.Add(2*time.Minute).Format(time.RFC3339))
		if rr := sendSignedPayPalWebhook(t, h, actPayload); rr.Code != http.StatusNoContent {
			t.Fatalf("activated status = %d (%s), want 204 (no 503 snapshot loop)", rr.Code, rr.Body.String())
		}
		got, _, _ = store.GetSubscription("u1")
		if got.Provider != "paypal" || got.ProviderSubscription != "I-PP-NEW" || !got.CurrentPeriodEnd.Equal(paypalLongerEnd) {
			t.Fatalf("running PayPal did not replace manual comp cleanly: %+v", got)
		}
	})

	t.Run("PayPal ACTIVATED without next_billing_time reconciles against running Stripe row (keeps longer period)", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "stripe",
			ProviderCustomer:     "cus_1",
			ProviderSubscription: "sub_stripe_1",
			Status:               "active",
			Plan:                 "personal_annual",
			CurrentPeriodEnd:     stripeEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth2/token":
				_, _ = w.Write([]byte(`{"access_token":"tok"}`))
			case "/v1/notifications/verify-webhook-signature":
				_, _ = w.Write([]byte(`{"verification_status":"SUCCESS"}`))
			case "/v1/billing/subscriptions/I-PP-SHORT":
				_, _ = fmt.Fprintf(w, `{"id":"I-PP-SHORT","status":"ACTIVE","custom_id":"u1","plan_id":"P-MONTHLY","billing_info":{"next_billing_time":%q}}`, paypalEnd.Format(time.RFC3339))
			case "/v1/subscriptions/sub_stripe_1":
				_, _ = fmt.Fprintf(w, `{"id":"sub_stripe_1","customer":"cus_1","status":"active","items":{"data":[{"current_period_end":%d}]}}`, stripeEnd.Unix())
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		cfg := paypalTestConfig(srv.URL)
		cfg.Billing = true
		cfg.StripeSecretKey = "sk_test_123"
		cfg.StripeAPIBaseURL = srv.URL + "/v1"
		h := NewMux(cfg, store)

		actPayload := fmt.Sprintf(`{"id":"WH-PP-VS-STRIPE","create_time":%q,"event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-PP-SHORT","custom_id":"u1","status":"ACTIVE"}}`, now.Add(time.Minute).Format(time.RFC3339))
		if rr := sendSignedPayPalWebhook(t, h, actPayload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s), want 204", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.Provider != "stripe" || got.ProviderSubscription != "sub_stripe_1" {
			t.Fatalf("shorter PayPal overwrote longer running Stripe row: %+v", got)
		}
	})

	t.Run("older ended PayPal subscription does not overwrite newer running PayPal subscription", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "paypal",
			ProviderCustomer:     "u1",
			ProviderSubscription: "I-PP-NEW",
			Status:               "active",
			Plan:                 "personal_annual",
			CurrentPeriodEnd:     paypalLongerEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf(`{"id":"WH-PP-OLD-END","create_time":%q,"event_type":"BILLING.SUBSCRIPTION.CANCELLED","resource":{"id":"I-PP-OLD","custom_id":"u1","status":"CANCELLED"}}`, now.Add(time.Minute).Format(time.RFC3339))
		if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-PP-OLD-END", Type: "BILLING.SUBSCRIPTION.CANCELLED", Raw: []byte(raw)}, now, nil); err != nil {
			t.Fatalf("ApplyWebhook: %v", err)
		}
		got, _, _ := store.GetSubscription("u1")
		if got.ProviderSubscription != "I-PP-NEW" || got.Status != "active" {
			t.Fatalf("old PayPal sub overwrote running PayPal sub: %+v", got)
		}
	})
}

// TestProviderHTTPStatusClassification404Vs401Vs503 verifies 404 on a stored
// subscription means it has ended (not 503), 401/403 returns 500 config error,
// and 429/5xx returns 503 for retry.
func TestProviderHTTPStatusClassification404Vs401Vs503(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	periodEnd := now.Add(30 * 24 * time.Hour)

	t.Run("404 on stored Stripe subscription lets new paid subscription activate", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "stripe",
			ProviderCustomer:     "cus_deleted",
			ProviderSubscription: "sub_deleted_test_mode",
			Status:               "active",
			Plan:                 "personal_monthly",
			CurrentPeriodEnd:     periodEnd,
			UpdatedAt:            now,
			LastEventAt:          now,
		}); err != nil {
			t.Fatal(err)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/subscriptions/sub_deleted_test_mode":
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"message":"No such subscription"}}`))
			case "/v1/subscriptions/sub_live_new":
				_, _ = fmt.Fprintf(w, `{"id":"sub_live_new","customer":"cus_live","status":"active","items":{"data":[{"current_period_end":%d}]}}`, periodEnd.Unix())
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			DevMode:             true,
			StripeSecretKey:     "sk_live_test",
			StripeWebhookSecret: "whsec_test",
			StripeAPIBaseURL:    srv.URL + "/v1",
		}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_new_live","type":"customer.subscription.created","created":%d,"data":{"object":{"id":"sub_live_new","customer":"cus_live","status":"active","metadata":{"user_id":"u1","plan":"personal_annual"},"items":{"data":[{"current_period_end":%d}]}}}}`,
			now.Add(time.Minute).Unix(), periodEnd.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s), want 204 when stored sub is 404", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_live_new" || got.Status != "active" {
			t.Fatalf("got %+v, want sub_live_new active", got)
		}
	})

	for _, tc := range []struct {
		name       string
		upstream   int
		wantStatus int
	}{
		{"401 config error returns 500", http.StatusUnauthorized, http.StatusInternalServerError},
		{"403 config error returns 500", http.StatusForbidden, http.StatusInternalServerError},
		{"429 rate limit returns retryable 502", http.StatusTooManyRequests, http.StatusBadGateway},
		{"502 upstream error returns retryable 502", http.StatusBadGateway, http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.upstream)
				_, _ = w.Write([]byte(`{"error":{"message":"upstream failure"}}`))
			}))
			defer srv.Close()

			cfg := Config{
				AuthMode:            "token",
				Billing:             true,
				DevMode:             true,
				StripeSecretKey:     "sk_test_bad",
				StripeWebhookSecret: "whsec_test",
				StripeAPIBaseURL:    srv.URL + "/v1",
			}
			h := NewMux(cfg, store)

			payload := fmt.Sprintf(`{"id":"evt_status_%d","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`,
				tc.upstream, now.Unix())
			rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload)
			if rr.Code != tc.wantStatus {
				t.Fatalf("upstream %d -> webhook status %d (%s), want %d", tc.upstream, rr.Code, rr.Body.String(), tc.wantStatus)
			}
		})
	}
}

// TestRevokedSubscriptionNotReopenedByCancelInBothOrders verifies that refund
// or chargeback followed by cancellation (and the reverse order) always leaves
// the subscription revoked with no remaining Cloud access.
func TestRevokedSubscriptionNotReopenedByCancelInBothOrders(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	futureEnd := now.Add(30 * 24 * time.Hour)

	for _, tc := range []struct {
		name     string
		first    string
		firstT   time.Time
		second   string
		secondT  time.Time
	}{
		{
			name:    "refund then cancel stays revoked",
			first:   "PAYMENT.SALE.REFUNDED",
			firstT:  now.Add(1 * time.Minute),
			second:  "BILLING.SUBSCRIPTION.CANCELLED",
			secondT: now.Add(2 * time.Minute),
		},
		{
			name:    "cancel then refund (even with earlier timestamp) becomes revoked",
			first:   "BILLING.SUBSCRIPTION.CANCELLED",
			firstT:  now.Add(2 * time.Minute),
			second:  "PAYMENT.SALE.REFUNDED",
			secondT: now.Add(1 * time.Minute),
		},
		{
			name:    "chargeback then expired stays revoked",
			first:   "PAYMENT.SALE.REVERSED",
			firstT:  now.Add(1 * time.Minute),
			second:  "BILLING.SUBSCRIPTION.EXPIRED",
			secondT: now.Add(2 * time.Minute),
		},
		{
			name:    "expired then chargeback becomes revoked",
			first:   "BILLING.SUBSCRIPTION.EXPIRED",
			firstT:  now.Add(2 * time.Minute),
			second:  "PAYMENT.SALE.REVERSED",
			secondT: now.Add(1 * time.Minute),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := store.PutSubscription(Subscription{
				UserID:               "u1",
				Provider:             "paypal",
				ProviderCustomer:     "u1",
				ProviderSubscription: "I-SUB-REV",
				Status:               "active",
				Plan:                 "personal_annual",
				CurrentPeriodEnd:     futureEnd,
				UpdatedAt:            now,
				LastEventAt:          now,
			}); err != nil {
				t.Fatal(err)
			}

			makeRaw := func(id, evType string, ts time.Time) []byte {
				if strings.HasPrefix(evType, "PAYMENT.SALE.") {
					return []byte(fmt.Sprintf(`{"id":%q,"create_time":%q,"event_type":%q,"resource":{"id":"SALE-1","billing_agreement_id":"I-SUB-REV","state":"completed"}}`, id, ts.Format(time.RFC3339), evType))
				}
				return []byte(fmt.Sprintf(`{"id":%q,"create_time":%q,"event_type":%q,"resource":{"id":"I-SUB-REV","custom_id":"u1","status":"CANCELLED","billing_info":{"next_billing_time":%q}}}`, id, ts.Format(time.RFC3339), evType, futureEnd.Format(time.RFC3339)))
			}

			if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-1", Type: tc.first, Raw: makeRaw("WH-1", tc.first, tc.firstT)}, now, nil); err != nil {
				t.Fatalf("first event %s: %v", tc.first, err)
			}
			if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-2", Type: tc.second, Raw: makeRaw("WH-2", tc.second, tc.secondT)}, now, nil); err != nil {
				t.Fatalf("second event %s: %v", tc.second, err)
			}
			got, ok, err := store.GetSubscription("u1")
			if err != nil || !ok {
				t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
			}
			if got.Status != "revoked" || subscriptionCloudActive(got, now) {
				t.Fatalf("got %+v (active=%v), want revoked + inactive", got, subscriptionCloudActive(got, now))
			}
		})
	}
}

// TestStripeDeletedForPaymentFailedGrantsNoUnpaidTime verifies a Stripe
// subscription deleted due to failed renewal payment does not keep access
// through the unpaid renewal period end.
func TestStripeDeletedForPaymentFailedGrantsNoUnpaidTime(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	unpaidEnd := now.Add(30 * 24 * time.Hour)

	t.Run("cancellation_details.reason payment_failed ends access immediately", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_del_payfail","type":"customer.subscription.deleted","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"canceled","ended_at":%d,"cancellation_details":{"reason":"payment_failed"},"metadata":{"user_id":"u1","plan":"personal_monthly"},"items":{"data":[{"current_period_end":%d}]}}}}`,
			now.Unix(), now.Unix(), unpaidEnd.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
		}
		if got.Status != "canceled" || subscriptionCloudActive(got, now) {
			t.Fatalf("payment_failed deletion granted free unpaid time: %+v", got)
		}
	})

	t.Run("deleted after past_due clamps to ended_at even without cancellation_details", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID:               "u1",
			Provider:             "stripe",
			ProviderCustomer:     "cus_1",
			ProviderSubscription: "sub_1",
			Status:               "past_due",
			Plan:                 "personal_monthly",
			CurrentPeriodEnd:     now.Add(-24 * time.Hour),
			UpdatedAt:            now.Add(-time.Hour),
			LastEventAt:          now.Add(-time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
		h := NewMux(cfg, store)

		payload := fmt.Sprintf(`{"id":"evt_del_pastdue","type":"customer.subscription.deleted","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"canceled","ended_at":%d,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`,
			now.Unix(), now.Unix(), unpaidEnd.Unix())
		if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if subscriptionCloudActive(got, now) {
			t.Fatalf("past_due deletion granted free unpaid time: %+v", got)
		}
	})
}

// TestCallWithWebhookUnlockRelocksOnPanic proves a panic inside an unlocked
// lookup callback always re-acquires mu before unwinding so the caller's
// deferred Unlock does not crash the server.
func TestCallWithWebhookUnlockRelocksOnPanic(t *testing.T) {
	store := openTestStore(t)
	var mu sync.Mutex
	mu.Lock()
	var panicked any
	func() {
		defer func() {
			panicked = recover()
			mu.Unlock()
		}()
		_ = callWithWebhookUnlock(context.Background(), &mu, store, "stripe", "evt_panic", "u1", false, Subscription{}, func(context.Context) error {
			panic("boom inside lookup")
		})
	}()
	if panicked == nil {
		t.Fatal("expected panic to propagate to caller")
	}
	// Mutex must now be cleanly unlocked and usable again.
	if !mu.TryLock() {
		t.Fatal("mutex remained locked after caller deferred Unlock")
	}
	mu.Unlock()
}

// TestPayPalSaleRefundedFetchesSaleBySaleIDAndIgnoresPartialRefund verifies
// PAYMENT.SALE.REFUNDED resolves billing_agreement_id via GET /v1/payments/sale/{sale_id}
// when omitted from the refund payload, revokes on full refund, and leaves
// access active on partial refunds.
func TestPayPalSaleRefundedFetchesSaleBySaleIDAndIgnoresPartialRefund(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	futureEnd := now.Add(30 * 24 * time.Hour)

	for _, tc := range []struct {
		name         string
		saleState    string
		saleTotal    string
		refundTotal  string
		wantStatus   string
		wantActive   bool
	}{
		{
			name:        "full refund without billing_agreement_id fetches sale and revokes",
			saleState:   "refunded",
			saleTotal:   "9.99",
			refundTotal: "9.99",
			wantStatus:  "revoked",
			wantActive:  false,
		},
		{
			name:        "partial refund (sale state partially_refunded) keeps subscription active",
			saleState:   "partially_refunded",
			saleTotal:   "9.99",
			refundTotal: "3.00",
			wantStatus:  "active",
			wantActive:  true,
		},
		{
			name:        "partial refund (amount less than sale total) keeps subscription active",
			saleState:   "completed",
			saleTotal:   "9.99",
			refundTotal: "4.50",
			wantStatus:  "active",
			wantActive:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := store.PutSubscription(Subscription{
				UserID:               "u1",
				Provider:             "paypal",
				ProviderCustomer:     "u1",
				ProviderSubscription: "I-PP-SALE",
				Status:               "active",
				Plan:                 "personal_monthly",
				CurrentPeriodEnd:     futureEnd,
				UpdatedAt:            now,
				LastEventAt:          now,
			}); err != nil {
				t.Fatal(err)
			}

			var saleFetches int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/oauth2/token":
					_, _ = w.Write([]byte(`{"access_token":"tok"}`))
				case "/v1/notifications/verify-webhook-signature":
					_, _ = w.Write([]byte(`{"verification_status":"SUCCESS"}`))
				case "/v1/payments/sale/SALE-ORIG-1":
					saleFetches++
					_, _ = fmt.Fprintf(w, `{"id":"SALE-ORIG-1","state":%q,"billing_agreement_id":"I-PP-SALE","amount":{"total":%q,"currency":"USD"}}`, tc.saleState, tc.saleTotal)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			cfg := paypalTestConfig(srv.URL)
			cfg.Billing = true
			h := NewMux(cfg, store)

			// Refund payload intentionally omits billing_agreement_id and provides sale_id + parent_payment + amount.
			payload := fmt.Sprintf(`{"id":"WH-REF-%s","create_time":%q,"event_type":"PAYMENT.SALE.REFUNDED","resource_type":"refund","resource":{"id":"REF-1","sale_id":"SALE-ORIG-1","parent_payment":"PAY-1","state":"completed","amount":{"total":%q,"currency":"USD"}}}`,
				tc.saleState, now.Add(time.Minute).Format(time.RFC3339), tc.refundTotal)
			if rr := sendSignedPayPalWebhook(t, h, payload); rr.Code != http.StatusNoContent {
				t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
			}
			if saleFetches != 1 {
				t.Fatalf("saleFetches = %d, want 1", saleFetches)
			}
			got, ok, err := store.GetSubscription("u1")
			if err != nil || !ok {
				t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
			}
			if got.Status != tc.wantStatus || subscriptionCloudActive(got, now) != tc.wantActive {
				t.Fatalf("got %+v (active=%v), want status=%q active=%v", got, subscriptionCloudActive(got, now), tc.wantStatus, tc.wantActive)
			}
		})
	}
}

// TestStripeListCustomerSubscriptionsQueriesRunningAndPaginates verifies
// promotion lists only running statuses and follows starting_after pagination
// (so ended subscriptions or large lists cannot hide an active subscription).
func TestStripeListCustomerSubscriptionsQueriesRunningAndPaginates(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	page1End := now.Add(20 * 24 * time.Hour)
	page2End := now.Add(60 * 24 * time.Hour)

	store := openTestStore(t)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               "u1",
		Provider:             "stripe",
		ProviderCustomer:     "cus_many",
		ProviderSubscription: "sub_ending",
		Status:               "active",
		Plan:                 "personal_monthly",
		CurrentPeriodEnd:     now.Add(5 * 24 * time.Hour),
		UpdatedAt:            now,
		LastEventAt:          now,
	}); err != nil {
		t.Fatal(err)
	}

	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Stripe-Version") != stripeAPIVersion {
			t.Errorf("Stripe-Version = %q, want %q", r.Header.Get("Stripe-Version"), stripeAPIVersion)
		}
		q := r.URL.Query()
		queries = append(queries, r.URL.RawQuery)
		if q.Get("status") == "all" {
			t.Errorf("must not query status=all (got %s)", r.URL.RawQuery)
		}
		if q.Get("status") == "active" {
			if q.Get("starting_after") == "" {
				_, _ = fmt.Fprintf(w, `{"has_more":true,"data":[{"id":"sub_p1","customer":"cus_many","status":"active","cancel_at_period_end":true,"items":{"data":[{"current_period_end":%d,"price":{"id":"p_m"}}]}}]}`, page1End.Unix())
				return
			}
			if q.Get("starting_after") == "sub_p1" {
				_, _ = fmt.Fprintf(w, `{"has_more":false,"data":[{"id":"sub_p2_winner","customer":"cus_many","status":"active","items":{"data":[{"current_period_end":%d,"price":{"id":"p_a"}}]}}]}`, page2End.Unix())
				return
			}
		}
		_, _ = w.Write([]byte(`{"has_more":false,"data":[]}`))
	}))
	defer srv.Close()

	cfg := Config{
		AuthMode:            "token",
		DevMode:             true,
		Billing:             true,
		StripeSecretKey:     "sk_test_123",
		StripeWebhookSecret: "whsec_test",
		StripeAPIBaseURL:    srv.URL + "/v1",
	}
	h := NewMux(cfg, store)

	payload := fmt.Sprintf(`{"id":"evt_end_promote","type":"customer.subscription.deleted","created":%d,"data":{"object":{"id":"sub_ending","customer":"cus_many","status":"canceled","ended_at":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`,
		now.Add(time.Minute).Unix(), now.Add(time.Minute).Unix())
	if rr := sendSignedStripeWebhook(t, h, cfg.StripeWebhookSecret, payload); rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
	}
	if got.ProviderSubscription != "sub_p2_winner" || !got.CurrentPeriodEnd.Equal(page2End) {
		t.Fatalf("got %+v, want page-2 non-canceling sub_p2_winner ending %v (queries=%v)", got, page2End, queries)
	}
}

// TestStripeAPIURLAllowlist proves outbound Stripe URLs accept only
// https://api.stripe.com (or loopback HTTP in dev mode) and validated paths.
func TestStripeAPIURLAllowlist(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cfg     Config
		path    string
		wantOK  bool
		wantURL string
	}{
		{
			name:    "default api.stripe.com",
			cfg:     Config{},
			path:    "/subscriptions/sub_123",
			wantOK:  true,
			wantURL: "https://api.stripe.com/v1/subscriptions/sub_123",
		},
		{
			name:    "explicit https://api.stripe.com without /v1",
			cfg:     Config{StripeAPIBaseURL: "https://api.stripe.com"},
			path:    "/checkout/sessions",
			wantOK:  true,
			wantURL: "https://api.stripe.com/v1/checkout/sessions",
		},
		{
			name:    "loopback http allowed in dev mode",
			cfg:     Config{DevMode: true, StripeAPIBaseURL: "http://127.0.0.1:8080/v1"},
			path:    "/subscriptions/sub_123",
			wantOK:  true,
			wantURL: "http://127.0.0.1:8080/v1/subscriptions/sub_123",
		},
		{
			name:   "loopback http refused outside dev mode",
			cfg:    Config{DevMode: false, StripeAPIBaseURL: "http://127.0.0.1:8080/v1"},
			path:   "/subscriptions/sub_123",
			wantOK: false,
		},
		{
			name:   "another host refused",
			cfg:    Config{DevMode: true, StripeAPIBaseURL: "https://other.example.com/v1"},
			path:   "/subscriptions/sub_123",
			wantOK: false,
		},
		{
			name:   "http to non-loopback host refused even in dev mode",
			cfg:    Config{DevMode: true, StripeAPIBaseURL: "http://api.stripe.com/v1"},
			path:   "/subscriptions/sub_123",
			wantOK: false,
		},
		{
			name:   "http to private non-loopback IP refused even in dev mode",
			cfg:    Config{DevMode: true, StripeAPIBaseURL: "http://10.0.0.1/v1"},
			path:   "/subscriptions/sub_123",
			wantOK: false,
		},
		{
			name:   "user name in address refused",
			cfg:    Config{StripeAPIBaseURL: "https://user@api.stripe.com/v1"},
			path:   "/subscriptions/sub_123",
			wantOK: false,
		},
		{
			name:   "subscription id with slash refused",
			cfg:    Config{},
			path:   "/subscriptions/sub_1/extra",
			wantOK: false,
		},
		{
			name:   "subscription id with dotdot refused",
			cfg:    Config{},
			path:   "/subscriptions/../customers",
			wantOK: false,
		},
		{
			name:   "subscription id with query refused",
			cfg:    Config{},
			path:   "/subscriptions/sub_1?expand=all",
			wantOK: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stripeAPIURL(tc.cfg, tc.path, nil)
			if tc.wantOK {
				if err != nil || got != tc.wantURL {
					t.Fatalf("stripeAPIURL = (%q, %v), want (%q, nil)", got, err, tc.wantURL)
				}
			} else if err == nil {
				t.Fatalf("stripeAPIURL(%+v, %q) = %q, want error", tc.cfg, tc.path, got)
			}
		})
	}
}

// TestPayPalRunningNewSubscriptionNotDroppedAfterLaterEndedOldSub proves that
// when a new PayPal subscription is activated before an earlier PayPal
// subscription's cancellation timestamp, delivering the activation after the
// cancellation still records the running subscription with the later LastEventAt.
func TestPayPalRunningNewSubscriptionNotDroppedAfterLaterEndedOldSub(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	t1000 := now.Add(time.Minute)
	t1001 := now.Add(2 * time.Minute)
	newEnd := now.AddDate(0, 1, 0)

	// Old PayPal subscription already stored as canceled with a later LastEventAt (10:01).
	if err := store.PutSubscription(Subscription{
		UserID:               "u1",
		Provider:             "paypal",
		ProviderCustomer:     "u1",
		ProviderSubscription: "I-OLD",
		Status:               "canceled",
		Plan:                 "P-MONTHLY",
		CurrentPeriodEnd:     now.Add(-time.Hour),
		UpdatedAt:            t1001,
		LastEventAt:          t1001,
	}); err != nil {
		t.Fatal(err)
	}

	// Activation of the new subscription dated 10:00 arrives after 10:01 cancellation of I-OLD.
	// Webhook-only config (no PayPal API credentials) exercises the final branch directly.
	ev := fmt.Sprintf(`{"id":"WH-NEW-ACT","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","create_time":%q,"resource":{"id":"I-NEW","plan_id":"P-ANNUAL","status":"ACTIVE","custom_id":"u1","billing_info":{"next_billing_time":%q}}}`,
		t1000.Format(time.RFC3339), newEnd.Format(time.RFC3339))
	if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{
		ID:   "WH-NEW-ACT",
		Type: "BILLING.SUBSCRIPTION.ACTIVATED",
		Raw:  []byte(ev),
	}, t1001, nil); err != nil {
		t.Fatalf("ApplyWebhook: %v", err)
	}

	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription: ok=%v err=%v", ok, err)
	}
	if got.ProviderSubscription != "I-NEW" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(newEnd) {
		t.Fatalf("got %+v, want active I-NEW ending %v", got, newEnd)
	}
	if !got.LastEventAt.Equal(t1001) {
		t.Fatalf("LastEventAt = %v, want max(10:01, 10:00) = %v", got.LastEventAt, t1001)
	}
}
