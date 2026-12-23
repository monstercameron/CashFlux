// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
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
		return fmt.Sprintf(`{"id":"evt_checkout_%s_%d","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":%q,"client_reference_id":"u1","metadata":{"plan":"personal_monthly"}}}}`, sub, minutes, at(minutes), sub)
	}
	state := func(minutes int, sub, status string) string {
		return fmt.Sprintf(`{"id":"evt_state_%s_%d","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":%q,"customer":"cus_1","status":%q,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, sub, minutes, at(minutes), sub, status, periodEnd.Unix())
	}
	unended := func(minutes int, sub, status string) string {
		return strings.Replace(state(minutes, sub, status), fmt.Sprintf(`"current_period_end":%d,`, periodEnd.Unix()), "", 1)
	}
	for _, test := range []struct {
		name        string
		events      []string
		sub, status string
		periodEnd   time.Time
	}{
		{"alone", []string{checkout(0, "sub_1")}, "sub_1", "trialing", time.Time{}},
		{"in order", []string{checkout(0, "sub_1"), state(1, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"after a newer state", []string{state(1, "sub_1", "active"), checkout(0, "sub_1")}, "sub_1", "active", periodEnd},
		{"after the end of the subscription", []string{state(1, "sub_1", "canceled"), checkout(0, "sub_1")}, "sub_1", "canceled", periodEnd},
		{"after a state of the same second", []string{state(0, "sub_1", "active"), checkout(0, "sub_1")}, "sub_1", "active", periodEnd},
		{"before a state of a moment earlier", []string{checkout(1, "sub_1"), state(0, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"before a state of the same second", []string{checkout(0, "sub_1"), state(0, "sub_1", "active")}, "sub_1", "active", periodEnd},
		{"before an earlier end of the subscription", []string{checkout(1, "sub_1"), state(0, "sub_1", "canceled")}, "sub_1", "canceled", periodEnd},
		{"before an earlier state without an end", []string{checkout(1, "sub_1"), unended(0, "sub_1", "incomplete")}, "sub_1", "trialing", time.Time{}},
		{"after a state just before it", []string{state(0, "sub_1", "active"), checkout(1, "sub_1")}, "sub_1", "active", periodEnd},
		{"of an earlier subscription", []string{state(5, "sub_2", "active"), checkout(0, "sub_1")}, "sub_2", "active", periodEnd},
		{"of the next subscription", []string{state(0, "sub_1", "canceled"), checkout(5, "sub_2")}, "sub_2", "trialing", time.Time{}},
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
