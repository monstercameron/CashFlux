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

func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	cur := make([]int, n)
	for i := range cur {
		cur[i] = i
	}
	var gen func(k int)
	gen = func(k int) {
		if k == n {
			cp := append([]int(nil), cur...)
			out = append(out, cp)
			return
		}
		for i := k; i < n; i++ {
			cur[k], cur[i] = cur[i], cur[k]
			gen(k + 1)
			cur[k], cur[i] = cur[i], cur[k]
		}
	}
	gen(0)
	return out
}

func TestEarlierStripeSubscriptionNeverOverwritesNewerInEveryOrder(t *testing.T) {
	start := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	at := func(minutes int) int64 { return start.Add(time.Duration(minutes) * time.Minute).Unix() }
	sub1End := start.AddDate(0, 1, 0)
	sub2End := start.AddDate(0, 2, 0)

	subEvent := func(id, eventType string, minutes int, subID, status string, periodEnd time.Time) string {
		return fmt.Sprintf(`{"id":%q,"type":%q,"created":%d,"data":{"object":{"id":%q,"customer":"cus_1","status":%q,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`,
			id, eventType, at(minutes), subID, status, periodEnd.Unix())
	}
	checkoutEvent := func(id string, minutes int, subID string) string {
		return fmt.Sprintf(`{"id":%q,"type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_1","subscription":%q,"client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`,
			id, at(minutes), subID)
	}

	runOrder := func(t *testing.T, cfg Config, events []string) Subscription {
		t.Helper()
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		h := NewMux(cfg, store)
		for _, ev := range events {
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(ev)))
			req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(ev), cfg.StripeWebhookSecret, time.Now().UTC()))
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusNoContent {
				t.Fatalf("webhook status = %d body %q", rr.Code, rr.Body.String())
			}
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription = %v/%v", ok, err)
		}
		return got
	}

	// Mock Stripe API returning the present ground-truth state of each subscription.
	stripeStates := map[string]map[string]any{}
	stripeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/subscriptions/")
		state, ok := stripeStates[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(state)
	}))
	defer stripeSrv.Close()

	// Case 1: sub_1 ended (past_due then deleted), sub_2 started (checkout then active).
	// Every one of the 24 arrival orders must end with sub_2 active until sub2End,
	// both without Stripe API and with Stripe API configured.
	t.Run("sub1 ended and sub2 active in all 24 orders", func(t *testing.T) {
		events := []struct {
			label, body string
		}{
			{"sub1_past_due", subEvent("evt_1", "customer.subscription.updated", 0, "sub_1", "past_due", sub1End)},
			{"sub1_deleted", subEvent("evt_2", "customer.subscription.deleted", 1, "sub_1", "canceled", sub1End)},
			{"sub2_checkout", checkoutEvent("evt_3", 2, "sub_2")},
			{"sub2_active", subEvent("evt_4", "customer.subscription.updated", 3, "sub_2", "active", sub2End)},
		}
		stripeStates["sub_1"] = map[string]any{
			"id": "sub_1", "customer": "cus_1", "status": "canceled",
			"current_period_end": sub1End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}
		stripeStates["sub_2"] = map[string]any{
			"id": "sub_2", "customer": "cus_1", "status": "active",
			"current_period_end": sub2End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}

		for _, withAPI := range []bool{false, true} {
			mode := "webhook_only"
			cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
			if withAPI {
				mode = "with_stripe_api"
				cfg.StripeSecretKey = "sk_test"
				cfg.StripeAPIBaseURL = stripeSrv.URL
			}
			for _, perm := range permutations(len(events)) {
				var names, ordered []string
				for _, idx := range perm {
					names = append(names, events[idx].label)
					ordered = append(ordered, events[idx].body)
				}
				t.Run(mode+"/"+strings.Join(names, "->"), func(t *testing.T) {
					got := runOrder(t, cfg, ordered)
					if got.ProviderSubscription != "sub_2" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(sub2End) {
						t.Fatalf("got %s %s until %v, want sub_2 active until %v",
							got.ProviderSubscription, got.Status, got.CurrentPeriodEnd, sub2End)
					}
				})
			}
		}
	})

	// Case 2: sub_1's deleted event has a LATER timestamp than sub_2's creation
	// (e.g. sub_1 reached period end after sub_2 started). With Stripe API able
	// to report present state, all 6 orders must end with sub_2 active.
	t.Run("sub1 deleted after sub2 started in all 6 orders", func(t *testing.T) {
		events := []struct {
			label, body string
		}{
			{"sub1_active", subEvent("evt_a", "customer.subscription.updated", 0, "sub_1", "active", sub1End)},
			{"sub2_active", subEvent("evt_b", "customer.subscription.updated", 2, "sub_2", "active", sub2End)},
			{"sub1_deleted_late", subEvent("evt_c", "customer.subscription.deleted", 5, "sub_1", "canceled", sub1End)},
		}
		stripeStates["sub_1"] = map[string]any{
			"id": "sub_1", "customer": "cus_1", "status": "canceled",
			"current_period_end": sub1End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}
		stripeStates["sub_2"] = map[string]any{
			"id": "sub_2", "customer": "cus_1", "status": "active",
			"current_period_end": sub2End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}
		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			StripeWebhookSecret: "whsec_test",
			StripeSecretKey:     "sk_test",
			StripeAPIBaseURL:    stripeSrv.URL,
			Metrics:             NewMetrics(),
		}
		for _, perm := range permutations(len(events)) {
			var names, ordered []string
			for _, idx := range perm {
				names = append(names, events[idx].label)
				ordered = append(ordered, events[idx].body)
			}
			t.Run(strings.Join(names, "->"), func(t *testing.T) {
				got := runOrder(t, cfg, ordered)
				if got.ProviderSubscription != "sub_2" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(sub2End) {
					t.Fatalf("got %s %s until %v, want sub_2 active until %v",
						got.ProviderSubscription, got.Status, got.CurrentPeriodEnd, sub2End)
				}
			})
		}
	})

	// Case 3: both sub_1 and sub_2 ended. With Stripe API reporting both canceled,
	// no permutation of the 4 events may resurrect either subscription as active.
	t.Run("both subscriptions ended in all 24 orders never resurrects", func(t *testing.T) {
		events := []struct {
			label, body string
		}{
			{"sub1_active", subEvent("evt_1", "customer.subscription.updated", 0, "sub_1", "active", sub1End)},
			{"sub1_deleted", subEvent("evt_2", "customer.subscription.deleted", 1, "sub_1", "canceled", sub1End)},
			{"sub2_active", subEvent("evt_3", "customer.subscription.updated", 2, "sub_2", "active", sub2End)},
			{"sub2_deleted", subEvent("evt_4", "customer.subscription.deleted", 3, "sub_2", "canceled", sub2End)},
		}
		stripeStates["sub_1"] = map[string]any{
			"id": "sub_1", "customer": "cus_1", "status": "canceled",
			"current_period_end": sub1End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}
		stripeStates["sub_2"] = map[string]any{
			"id": "sub_2", "customer": "cus_1", "status": "canceled",
			"current_period_end": sub2End.Unix(),
			"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
		}
		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			StripeWebhookSecret: "whsec_test",
			StripeSecretKey:     "sk_test",
			StripeAPIBaseURL:    stripeSrv.URL,
			Metrics:             NewMetrics(),
		}
		for _, perm := range permutations(len(events)) {
			var names, ordered []string
			for _, idx := range perm {
				names = append(names, events[idx].label)
				ordered = append(ordered, events[idx].body)
			}
			t.Run(strings.Join(names, "->"), func(t *testing.T) {
				got := runOrder(t, cfg, ordered)
				if got.Status != "canceled" {
					t.Fatalf("got %s %s, want canceled (must not resurrect ended subscription)",
						got.ProviderSubscription, got.Status)
				}
			})
		}
	})

	// Case 4: transient Stripe API failure during cross-subscription lookup
	// returns 502 and leaves the webhook event unrecorded so Stripe's retry succeeds.
	t.Run("transient Stripe API failure leaves event unrecorded for retry", func(t *testing.T) {
		failAPI := true
		flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if failAPI {
				http.Error(w, "stripe busy", http.StatusServiceUnavailable)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/subscriptions/")
			state := map[string]any{
				"id": id, "customer": "cus_1", "status": "canceled",
				"current_period_end": sub1End.Unix(),
				"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
			}
			if id == "sub_2" {
				state["status"] = "active"
				state["current_period_end"] = sub2End.Unix()
			}
			_ = json.NewEncoder(w).Encode(state)
		}))
		defer flaky.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{
			AuthMode:            "token",
			Billing:             true,
			StripeWebhookSecret: "whsec_test",
			StripeSecretKey:     "sk_test",
			StripeAPIBaseURL:    flaky.URL,
			Metrics:             NewMetrics(),
		}
		h := NewMux(cfg, store)
		send := func(ev string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(ev)))
			req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(ev), cfg.StripeWebhookSecret, time.Now().UTC()))
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			return rr
		}
		if rr := send(subEvent("evt_s1", "customer.subscription.updated", 0, "sub_1", "active", sub1End)); rr.Code != http.StatusNoContent {
			t.Fatalf("seed sub_1 = %d", rr.Code)
		}
		ev2 := subEvent("evt_s2", "customer.subscription.updated", 2, "sub_2", "active", sub2End)
		if rr := send(ev2); rr.Code != http.StatusBadGateway {
			t.Fatalf("transient Stripe error = %d, want 502", rr.Code)
		}
		failAPI = false
		if rr := send(ev2); rr.Code != http.StatusNoContent {
			t.Fatalf("retried webhook = %d body %q", rr.Code, rr.Body.String())
		}
		got, ok, err := store.GetSubscription("u1")
		if err != nil || !ok || got.ProviderSubscription != "sub_2" || got.Status != "active" {
			t.Fatalf("after retry = %+v/%v/%v, want sub_2 active", got, ok, err)
		}
	})
}
