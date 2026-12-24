// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The end of a checkout opens a subscription. It never takes the place of what the events of the
// subscription said, or of a subscription that came after it, in whatever order they arrive.
func TestACheckoutLeavesTheSubscriptionAsItStands(t *testing.T) {
	start := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	at := func(minutes int) int64 { return start.Add(time.Duration(minutes) * time.Minute).Unix() }
	periodEnd := start.AddDate(0, 1, 0)
	checkout := func(minutes int, sub string) string {
		return fmt.Sprintf(`{"id":"evt_checkout_%s_%d","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":%q,"client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, sub, minutes, at(minutes), sub)
	}
	state := func(minutes int, sub, status string) string {
		return fmt.Sprintf(`{"id":"evt_state_%s_%d","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":%q,"customer":"cus_1","status":%q,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, sub, minutes, at(minutes), sub, status, periodEnd.Unix())
	}
	unended := func(minutes int, sub, status string) string {
		return strings.Replace(state(minutes, sub, status), fmt.Sprintf(`"current_period_end":%d,`, periodEnd.Unix()), "", 1)
	}
	provisionalEnd := func(minutes int) time.Time {
		return start.Add(time.Duration(minutes) * time.Minute).Add(provisionalCheckoutGrace)
	}
	for _, test := range []struct {
		name        string
		events      []string
		sub, status string
		periodEnd   time.Time
	}{
		{"alone", []string{checkout(0, "sub_1")}, "sub_1", "active", provisionalEnd(0)},
		{"in order", []string{checkout(0, "sub_1"), state(1, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"after a newer state", []string{state(1, "sub_1", "active"), checkout(0, "sub_1")}, "sub_1", "active", periodEnd},
		{"after the end of the subscription", []string{state(1, "sub_1", "canceled"), checkout(0, "sub_1")}, "sub_1", "canceled", periodEnd},
		{"after a state of the same second", []string{state(0, "sub_1", "active"), checkout(0, "sub_1")}, "sub_1", "active", periodEnd},
		{"before a state of a moment earlier", []string{checkout(1, "sub_1"), state(0, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"before a state of the same second", []string{checkout(0, "sub_1"), state(0, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"before an earlier end of the subscription", []string{checkout(1, "sub_1"), state(0, "sub_1", "canceled")}, "sub_1", "canceled", periodEnd},
		{"before an earlier state without an end", []string{checkout(1, "sub_1"), unended(0, "sub_1", "incomplete")}, "sub_1", "active", provisionalEnd(1)},
		{"after a state just before it", []string{state(0, "sub_1", "active"), checkout(1, "sub_1")}, "sub_1", "active", periodEnd},
		{"of an earlier subscription", []string{state(5, "sub_2", "active"), checkout(0, "sub_1")}, "sub_2", "active", periodEnd},
		{"of the next subscription", []string{state(0, "sub_1", "canceled"), checkout(5, "sub_2")}, "sub_2", "active", provisionalEnd(5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
				t.Fatal(err)
			}
			cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
			h := NewMux(cfg, store)
			for _, event := range test.events {
				req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(event)))
				req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(event), cfg.StripeWebhookSecret, time.Now().UTC()))
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusNoContent {
					t.Fatalf("webhook: %d %s", w.Code, w.Body)
				}
			}
			got, ok, err := store.GetSubscription("u1")
			if err != nil || !ok {
				t.Fatalf("subscription: %v, %v", ok, err)
			}
			if got.ProviderSubscription != test.sub || got.Status != test.status || !got.CurrentPeriodEnd.Equal(test.periodEnd) {
				t.Errorf("got %s %s until %v, want %s %s until %v", got.ProviderSubscription, got.Status, got.CurrentPeriodEnd, test.sub, test.status, test.periodEnd)
			}
		})
	}
}

func TestStripeCheckoutSessionPaymentStatus(t *testing.T) {
	start := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	periodEnd := start.AddDate(0, 1, 0)
	send := func(t *testing.T, h http.Handler, secret, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(body)))
		req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(body), secret, time.Now().UTC()))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("webhook: %d %s", w.Code, w.Body)
		}
	}

	for _, tc := range []struct {
		name       string
		event      string
		wantStatus string
		wantActive bool
		wantEnd    bool
	}{
		{
			name:       "paid checkout opens active subscription with bounded end date",
			event:      fmt.Sprintf(`{"id":"evt_paid","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, start.Unix()),
			wantStatus: "active",
			wantActive: true,
			wantEnd:    true,
		},
		{
			name:       "no_payment_required checkout opens trialing subscription with bounded trial end",
			event:      fmt.Sprintf(`{"id":"evt_trial","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"no_payment_required","metadata":{"plan":"personal_annual"}}}}`, start.Unix()),
			wantStatus: "trialing",
			wantActive: true,
			wantEnd:    true,
		},
		{
			name:       "unpaid checkout stays incomplete and grants no access",
			event:      fmt.Sprintf(`{"id":"evt_unpaid","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly"}}}}`, start.Unix()),
			wantStatus: "incomplete",
			wantActive: false,
		},
		{
			name:       "metadata cannot raise unpaid checkout to active",
			event:      fmt.Sprintf(`{"id":"evt_unpaid_meta","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly","status":"active","subscription_status":"active"}}}}`, start.Unix()),
			wantStatus: "incomplete",
			wantActive: false,
		},
		{
			name:       "missing payment_status stays incomplete even when metadata claims active",
			event:      fmt.Sprintf(`{"id":"evt_missing_meta","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","metadata":{"plan":"personal_monthly","status":"active","subscription_status":"active"}}}}`, start.Unix()),
			wantStatus: "incomplete",
			wantActive: false,
		},
		{
			name:       "missing payment_status without metadata stays incomplete",
			event:      fmt.Sprintf(`{"id":"evt_missing","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","metadata":{"plan":"personal_monthly"}}}}`, start.Unix()),
			wantStatus: "incomplete",
			wantActive: false,
		},
		{
			name:       "async_payment_succeeded with unpaid payment_status stays incomplete",
			event:      fmt.Sprintf(`{"id":"evt_async_unpaid","type":"checkout.session.async_payment_succeeded","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly","status":"active"}}}}`, start.Unix()),
			wantStatus: "incomplete",
			wantActive: false,
		},
		{
			name:       "subscription active event without period end does not invent a 24-hour cutoff",
			event:      fmt.Sprintf(`{"id":"evt_sub_noend","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"active","metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, start.Unix()),
			wantStatus: "active",
			wantActive: true,
			wantEnd:    false,
		},
		{
			name:       "subscription trialing event without trial_end does not invent a 24-hour cutoff",
			event:      fmt.Sprintf(`{"id":"evt_trial_noend","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"trialing","metadata":{"user_id":"u1","plan":"personal_annual"}}}}`, start.Unix()),
			wantStatus: "trialing",
			wantActive: true,
			wantEnd:    false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
				t.Fatal(err)
			}
			cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
			h := NewMux(cfg, store)
			send(t, h, cfg.StripeWebhookSecret, tc.event)

			got, ok, err := store.GetSubscription("u1")
			if err != nil || !ok {
				t.Fatalf("subscription: %v, %v", ok, err)
			}
			if got.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q", got.Status, tc.wantStatus)
			}
			if active := subscriptionCloudActive(got, start); active != tc.wantActive {
				t.Fatalf("subscriptionCloudActive = %v, want %v", active, tc.wantActive)
			}
			if tc.wantEnd {
				var end time.Time
				if tc.wantStatus == "trialing" {
					end = got.TrialEnd
				} else {
					end = got.CurrentPeriodEnd
				}
				if end.IsZero() {
					t.Fatalf("expected non-zero end date for %q subscription, got %+v", tc.wantStatus, got)
				}
				if subscriptionCloudActive(got, end.Add(time.Second)) {
					t.Fatalf("subscription stayed active past its end date %v: %+v", end, got)
				}
			}
		})
	}

	t.Run("unpaid checkout transitions to active once subscription event confirms payment", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
		h := NewMux(cfg, store)
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_unpaid_open","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly","subscription_status":"active"}}}}`, start.Add(time.Minute).Unix()))
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok || subscriptionCloudActive(got, start) {
			t.Fatalf("expected inactive subscription after unpaid checkout, got %+v (ok=%v err=%v)", got, ok, err)
		}
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_sub_paid","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"active","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, start.Unix(), periodEnd.Unix()))
		got, ok, err = store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("subscription after update: %v, %v", ok, err)
		}
		if got.Status != "active" || !got.CurrentPeriodEnd.Equal(periodEnd) || !subscriptionCloudActive(got, start) {
			t.Fatalf("expected active subscription with periodEnd %v, got %+v", periodEnd, got)
		}
	})

	t.Run("unpaid checkout transitions to active on async_payment_succeeded", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
		h := NewMux(cfg, store)
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_unpaid_1","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly","subscription_status":"active"}}}}`, start.Unix()))
		got, _, _ := store.GetSubscription("u1")
		if got.Status != "incomplete" || subscriptionCloudActive(got, start) {
			t.Fatalf("after unpaid checkout: %+v", got)
		}
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_async_ok","type":"checkout.session.async_payment_succeeded","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, start.Add(5*time.Minute).Unix()))
		got, _, _ = store.GetSubscription("u1")
		if got.Status != "active" || got.CurrentPeriodEnd.IsZero() || !subscriptionCloudActive(got, start.Add(5*time.Minute)) {
			t.Fatalf("after async_payment_succeeded: %+v, want active with non-zero CurrentPeriodEnd", got)
		}
		if subscriptionCloudActive(got, got.CurrentPeriodEnd.Add(time.Second)) {
			t.Fatalf("after async_payment_succeeded stayed active past %v", got.CurrentPeriodEnd)
		}
	})

	t.Run("unpaid checkout transitions to incomplete_expired on async_payment_failed and allows retry", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
		h := NewMux(cfg, store)
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_unpaid_f1","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly"}}}}`, start.Unix()))
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_async_fail","type":"checkout.session.async_payment_failed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly"}}}}`, start.Add(10*time.Minute).Unix()))
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("subscription: %v/%v", ok, err)
		}
		if got.Status != "incomplete_expired" || subscriptionCloudActive(got, start.Add(10*time.Minute)) {
			t.Fatalf("after async_payment_failed = %+v, want incomplete_expired and inactive", got)
		}
		if allowed, reason, err := checkoutAllowed(store, "u1"); err != nil || !allowed {
			t.Fatalf("checkoutAllowed after async_payment_failed = %v (%q) err=%v, want true", allowed, reason, err)
		}
	})

	t.Run("late async_payment_failed never overwrites confirmed active subscription", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
		h := NewMux(cfg, store)
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_active_sub2","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_2","customer":"cus_1","status":"active","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, start.Add(10*time.Minute).Unix(), periodEnd.Unix()))
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_late_fail_sub1","type":"checkout.session.async_payment_failed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_1","client_reference_id":"u1","payment_status":"unpaid","metadata":{"plan":"personal_monthly"}}}}`, start.Add(5*time.Minute).Unix()))
		got, _, _ := store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_2" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(periodEnd) {
			t.Fatalf("late async_payment_failed overwrote active sub_2: %+v", got)
		}
	})

	t.Run("paid checkout fetches exact current_period_end from Stripe when API key is configured", func(t *testing.T) {
		stripeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/subscriptions/sub_api" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 "sub_api",
				"customer":           "cus_1",
				"status":             "active",
				"current_period_end": periodEnd.Unix(),
				"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
			})
		}))
		defer stripeSrv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{
			AuthMode:            "token",
			DevMode:             true,
			Billing:             true,
			StripeWebhookSecret: "whsec_test",
			StripeSecretKey:     "sk_test",
			StripeAPIBaseURL:    stripeSrv.URL,
			Metrics:             NewMetrics(),
		}
		h := NewMux(cfg, store)
		send(t, h, cfg.StripeWebhookSecret, fmt.Sprintf(`{"id":"evt_paid_api","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":"sub_api","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, start.Unix()))
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("subscription: %v/%v", ok, err)
		}
		if got.Status != "active" || !got.CurrentPeriodEnd.Equal(periodEnd) {
			t.Fatalf("got %+v, want active until %v", got, periodEnd)
		}
	})
}
