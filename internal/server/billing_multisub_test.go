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
		if r.URL.Path == "/subscriptions" {
			cust := r.URL.Query().Get("customer")
			var list []map[string]any
			for _, state := range stripeStates {
				if state["customer"] == cust {
					list = append(list, state)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
			return
		}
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
			cfg := Config{AuthMode: "token", DevMode: true, Billing: true, StripeWebhookSecret: "whsec_test", Metrics: NewMetrics()}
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
			DevMode:             true,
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
			DevMode:             true,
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
			DevMode:             true,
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

func TestStripeEarlierSubFollowUpFixes(t *testing.T) {
	start := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	at := func(minutes int) int64 { return start.Add(time.Duration(minutes) * time.Minute).Unix() }
	sub1End := start.AddDate(0, 1, 0)
	sub2End := start.AddDate(0, 2, 0)

	sendStripe := func(t *testing.T, h http.Handler, secret, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(body)))
		req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(body), secret, time.Now().UTC()))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Finding 1: cancel_at_period_end must never convert a running subscription to
	// "canceled"; it is only a tiebreaker between two running subscriptions.
	t.Run("cancel_at_period_end keeps running subscription active and acts only as tiebreaker", func(t *testing.T) {
		stripeStates := map[string]map[string]any{
			"sub_a": {
				"id": "sub_a", "customer": "cus_1", "status": "canceled",
				"current_period_end": sub1End.Unix(),
				"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
			},
			"sub_b": {
				"id": "sub_b", "customer": "cus_1", "status": "active",
				"cancel_at_period_end": true,
				"current_period_end":   sub2End.Unix(),
				"metadata":             map[string]string{"user_id": "u1", "plan": "personal_monthly"},
			},
			"sub_c": {
				"id": "sub_c", "customer": "cus_1", "status": "active",
				"cancel_at_period_end": false,
				"current_period_end":   sub2End.Unix(),
				"metadata":             map[string]string{"user_id": "u1", "plan": "personal_monthly"},
			},
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions" {
				var list []map[string]any
				for _, s := range stripeStates {
					if s["customer"] == r.URL.Query().Get("customer") {
						list = append(list, s)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/subscriptions/")
			state, ok := stripeStates[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(state)
		}))
		defer srv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{
			AuthMode: "token", DevMode: true, Billing: true,
			StripeWebhookSecret: "whsec_test", StripeSecretKey: "sk_test", StripeAPIBaseURL: srv.URL,
		}
		h := NewMux(cfg, store)

		// User schedules cancel at period end on sub_b -> must stay "active".
		evB := fmt.Sprintf(`{"id":"evt_b_cap","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_b","customer":"cus_1","status":"active","cancel_at_period_end":true,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(2), sub2End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, evB); rr.Code != http.StatusNoContent {
			t.Fatalf("evB = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_b" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(sub2End) {
			t.Fatalf("after cancel_at_period_end = %+v, want sub_b active until %v", got, sub2End)
		}

		// Late deleted event from ended sub_a arrives (with later timestamp) -> sub_b stays active.
		evA := fmt.Sprintf(`{"id":"evt_a_del","type":"customer.subscription.deleted","created":%d,"data":{"object":{"id":"sub_a","customer":"cus_1","status":"canceled","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(5), sub1End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, evA); rr.Code != http.StatusNoContent {
			t.Fatalf("evA = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ = store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_b" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(sub2End) {
			t.Fatalf("after late sub_a deleted = %+v, want sub_b active until %v", got, sub2End)
		}

		// A new non-canceling sub_c beats canceling sub_b as tiebreaker.
		evC := fmt.Sprintf(`{"id":"evt_c_act","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_c","customer":"cus_1","status":"active","cancel_at_period_end":false,"current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(6), sub2End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, evC); rr.Code != http.StatusNoContent {
			t.Fatalf("evC = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ = store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_c" || got.Status != "active" {
			t.Fatalf("non-canceling sub_c did not beat canceling sub_b: %+v", got)
		}
	})

	// Finding 2: running paid Stripe replaces manual comp rows and reconciles with PayPal rows
	// even when Stripe API credentials are configured.
	t.Run("running paid Stripe replaces manual comp row", func(t *testing.T) {
		stripeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions/sub_paid" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "sub_paid", "customer": "cus_paid", "status": "active",
					"current_period_end": sub2End.Unix(),
					"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer stripeSrv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID: "u1", Provider: manualProvider,
			ProviderCustomer: "manual:u1", ProviderSubscription: "manual:u1",
			Status: "active", Plan: "comp", UpdatedAt: start,
		}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{
			AuthMode: "token", DevMode: true, Billing: true,
			StripeWebhookSecret: "whsec_test", StripeSecretKey: "sk_test", StripeAPIBaseURL: stripeSrv.URL,
		}
		h := NewMux(cfg, store)

		ev := fmt.Sprintf(`{"id":"evt_paid_over_manual","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_paid","subscription":"sub_paid","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, at(1))
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev); rr.Code != http.StatusNoContent {
			t.Fatalf("webhook = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.Provider != "stripe" || got.ProviderCustomer != "cus_paid" || got.ProviderSubscription != "sub_paid" || got.Status != "active" {
			t.Fatalf("manual row was not replaced by paid Stripe: %+v", got)
		}
	})

	t.Run("running paid Stripe replaces ended or shorter PayPal row", func(t *testing.T) {
		stripeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions/sub_s1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "sub_s1", "customer": "cus_s1", "status": "active",
					"current_period_end": sub2End.Unix(),
					"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer stripeSrv.Close()

		ppMux := http.NewServeMux()
		ppStatus := "CANCELLED"
		ppEnd := sub1End
		ppMux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok"})
		})
		ppMux.HandleFunc("/v1/billing/subscriptions/I-PP1", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "I-PP1", "plan_id": "P-MONTHLY", "status": ppStatus, "custom_id": "u1",
				"billing_info": map[string]any{"next_billing_time": ppEnd.Format(time.RFC3339)},
			})
		})
		ppSrv := httptest.NewServer(ppMux)
		defer ppSrv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID: "u1", Provider: "paypal",
			ProviderCustomer: "u1", ProviderSubscription: "I-PP1",
			Status: "active", Plan: "P-MONTHLY", CurrentPeriodEnd: sub1End,
			UpdatedAt: start, LastEventAt: start,
		}); err != nil {
			t.Fatal(err)
		}
		cfg := paypalTestConfig(ppSrv.URL)
		cfg.AuthMode = "token"
		cfg.Billing = true
		cfg.StripeWebhookSecret = "whsec_test"
		cfg.StripeSecretKey = "sk_test"
		cfg.StripeAPIBaseURL = stripeSrv.URL
		h := NewMux(cfg, store)

		// PayPal reports CANCELLED -> incoming active Stripe replaces it.
		ev := fmt.Sprintf(`{"id":"evt_stripe_over_pp","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_s1","customer":"cus_s1","status":"active","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(2), sub2End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev); rr.Code != http.StatusNoContent {
			t.Fatalf("webhook = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.Provider != "stripe" || got.ProviderSubscription != "sub_s1" || got.Status != "active" {
			t.Fatalf("ended PayPal row was not replaced by active Stripe: %+v", got)
		}

		// Both active: PayPal runs longer than incoming Stripe -> keep PayPal;
		// Stripe runs longer than PayPal -> replace with Stripe.
		ppStatus = "ACTIVE"
		ppEnd = start.AddDate(1, 0, 0)
		if err := store.PutSubscription(Subscription{
			UserID: "u1", Provider: "paypal",
			ProviderCustomer: "u1", ProviderSubscription: "I-PP1",
			Status: "active", Plan: "P-ANNUAL", CurrentPeriodEnd: ppEnd,
			UpdatedAt: start, LastEventAt: start,
		}); err != nil {
			t.Fatal(err)
		}
		ev2 := fmt.Sprintf(`{"id":"evt_stripe_shorter_than_pp","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_s1","customer":"cus_s1","status":"active","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(3), sub2End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev2); rr.Code != http.StatusNoContent {
			t.Fatalf("webhook = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ = store.GetSubscription("u1")
		if got.Provider != "paypal" || got.ProviderSubscription != "I-PP1" {
			t.Fatalf("longer active PayPal should stay when Stripe is shorter: %+v", got)
		}

		ppEnd = sub1End
		if err := store.PutSubscription(Subscription{
			UserID: "u1", Provider: "paypal",
			ProviderCustomer: "u1", ProviderSubscription: "I-PP1",
			Status: "active", Plan: "P-MONTHLY", CurrentPeriodEnd: ppEnd,
			UpdatedAt: start, LastEventAt: start,
		}); err != nil {
			t.Fatal(err)
		}
		ev3 := fmt.Sprintf(`{"id":"evt_stripe_longer_than_pp","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_s1","customer":"cus_s1","status":"active","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(4), sub2End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev3); rr.Code != http.StatusNoContent {
			t.Fatalf("webhook = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ = store.GetSubscription("u1")
		if got.Provider != "stripe" || got.ProviderSubscription != "sub_s1" {
			t.Fatalf("longer active Stripe should replace shorter active PayPal: %+v", got)
		}
	})

	// Finding 3: when the stored Stripe subscription ends and another Stripe
	// subscription of the same customer is still running, promote the running one.
	t.Run("ending stored Stripe subscription promotes another running subscription of same customer", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions" && r.URL.Query().Get("customer") == "cus_1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{
							"id": "sub_1", "customer": "cus_1", "status": "canceled",
							"current_period_end": sub1End.Unix(),
							"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
						},
						{
							"id": "sub_2", "customer": "cus_1", "status": "active",
							"current_period_end": sub2End.Unix(),
							"metadata":           map[string]string{"user_id": "u1", "plan": "personal_annual"},
						},
					},
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: start}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutSubscription(Subscription{
			UserID: "u1", Provider: "stripe",
			ProviderCustomer: "cus_1", ProviderSubscription: "sub_1",
			Status: "active", Plan: "personal_monthly", CurrentPeriodEnd: sub1End,
			UpdatedAt: start, LastEventAt: start,
		}); err != nil {
			t.Fatal(err)
		}
		cfg := Config{
			AuthMode: "token", DevMode: true, Billing: true,
			StripeWebhookSecret: "whsec_test", StripeSecretKey: "sk_test", StripeAPIBaseURL: srv.URL,
		}
		h := NewMux(cfg, store)

		ev := fmt.Sprintf(`{"id":"evt_sub1_ended","type":"customer.subscription.deleted","created":%d,"data":{"object":{"id":"sub_1","customer":"cus_1","status":"canceled","current_period_end":%d,"metadata":{"user_id":"u1","plan":"personal_monthly"}}}}`, at(10), sub1End.Unix())
		if rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev); rr.Code != http.StatusNoContent {
			t.Fatalf("webhook = %d %q", rr.Code, rr.Body.String())
		}
		got, _, _ := store.GetSubscription("u1")
		if got.ProviderSubscription != "sub_2" || got.Status != "active" || !got.CurrentPeriodEnd.Equal(sub2End) {
			t.Fatalf("got %+v, want promoted running sub_2 active until %v", got, sub2End)
		}
	})

	// Finding 4: webhook mutex must be released while waiting on Stripe HTTP lookups
	// so a slow lookup does not stall unrelated webhooks.
	t.Run("webhook mutex is released during Stripe HTTP lookup", func(t *testing.T) {
		lookupStarted := make(chan struct{})
		releaseLookup := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions/sub_u1_new" {
				close(lookupStarted)
				<-releaseLookup
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "sub_u1_new", "customer": "cus_u1", "status": "active",
					"current_period_end": sub2End.Unix(),
					"metadata":           map[string]string{"user_id": "u1", "plan": "personal_monthly"},
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		store := openTestStore(t)
		for _, uid := range []string{"u1", "u2"} {
			if err := store.UpsertUser(User{ID: uid, Provider: "github", Subject: uid, CreatedAt: start}); err != nil {
				t.Fatal(err)
			}
		}
		cfg := Config{
			AuthMode: "token", DevMode: true, Billing: true,
			StripeWebhookSecret: "whsec_test", StripeSecretKey: "sk_test", StripeAPIBaseURL: srv.URL,
		}
		h := NewMux(cfg, store)

		u1Done := make(chan int, 1)
		go func() {
			ev1 := fmt.Sprintf(`{"id":"evt_u1_slow","type":"checkout.session.completed","created":%d,"data":{"object":{"customer":"cus_u1","subscription":"sub_u1_new","client_reference_id":"u1","payment_status":"paid","metadata":{"plan":"personal_monthly"}}}}`, at(1))
			rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev1)
			u1Done <- rr.Code
		}()

		select {
		case <-lookupStarted:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for u1 Stripe lookup to start")
		}

		// While u1 is blocked in HTTP lookup, u2's webhook must finish immediately.
		u2Done := make(chan int, 1)
		go func() {
			ev2 := fmt.Sprintf(`{"id":"evt_u2_fast","type":"customer.subscription.updated","created":%d,"data":{"object":{"id":"sub_u2","customer":"cus_u2","status":"active","current_period_end":%d,"metadata":{"user_id":"u2","plan":"personal_monthly"}}}}`, at(1), sub2End.Unix())
			rr := sendStripe(t, h, cfg.StripeWebhookSecret, ev2)
			u2Done <- rr.Code
		}()

		select {
		case code := <-u2Done:
			if code != http.StatusNoContent {
				close(releaseLookup)
				t.Fatalf("u2 webhook status = %d, want 204", code)
			}
		case <-time.After(2 * time.Second):
			close(releaseLookup)
			t.Fatal("u2 webhook stalled while u1 was blocked in Stripe HTTP lookup (mutex held across HTTP)")
		}

		close(releaseLookup)
		if code := <-u1Done; code != http.StatusNoContent {
			t.Fatalf("u1 webhook status = %d, want 204", code)
		}
	})
}
