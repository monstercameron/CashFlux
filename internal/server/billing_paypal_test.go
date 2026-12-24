// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// mockPayPal stands in for PayPal's REST API: it hands out an access token,
// returns a created subscription with an approval link, and verifies webhooks
// with a configurable verdict.
func mockPayPal(t *testing.T, verifyStatus string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "A21AAtok"})
	})
	mux.HandleFunc("/v1/billing/subscriptions", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "I-SUB123",
			"status": "APPROVAL_PENDING",
			"links": []map[string]string{
				{"rel": "self", "href": "https://api/self"},
				{"rel": "approve", "href": "https://paypal/checkout/I-SUB123"},
			},
		})
	})
	mux.HandleFunc("/v1/notifications/verify-webhook-signature", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"verification_status": verifyStatus})
	})
	return httptest.NewServer(mux)
}

func paypalTestConfig(base string) Config {
	return Config{
		PayPalClientID:     "cid",
		PayPalClientSecret: "csecret",
		PayPalAPIBaseURL:   base,
		DevMode:            true,
		PayPalWebhookID:    "WH-1",
		PayPalPlanAnnual:   "P-ANNUAL",
		PayPalPlanMonthly:  "P-MONTHLY",
		PayPalReturnURL:    "https://app/success",
		PayPalCancelURL:    "https://app/cancel",
	}
}

func TestPayPalAPIURLRejectsUnapprovedDestinations(t *testing.T) {
	for _, base := range []string{
		"http://169.254.169.254",
		"https://paypal.example.com",
		"https://api-m.paypal.com@evil.example",
		"https://api-m.paypal.com/redirect",
	} {
		cfg := paypalTestConfig(base)
		cfg.DevMode = false
		if _, err := paypalAPIURL(cfg, "/v1/oauth2/token"); err == nil {
			t.Errorf("paypalAPIURL accepted unapproved base %q", base)
		}
	}
	if _, err := paypalAPIURL(paypalTestConfig("http://127.0.0.1:8080"), "/v1/billing/subscriptions/I-SUB123"); err != nil {
		t.Fatalf("paypalAPIURL rejected valid subscription lookup path: %v", err)
	}
	if _, err := paypalAPIURL(paypalTestConfig("http://127.0.0.1:8080"), "/v1/billing/plans/P-ANNUAL"); err != nil {
		t.Fatalf("paypalAPIURL rejected valid plan lookup path: %v", err)
	}
	for _, badPath := range []string{
		"/arbitrary",
		"/v1/billing/subscriptions/",
		"/v1/billing/subscriptions/../evil",
		"/v1/billing/subscriptions/I-SUB123/cancel",
		"/v1/billing/subscriptions/I-SUB123?foo=bar",
		"/v1/billing/plans/",
		"/v1/billing/plans/../evil",
		"/v1/billing/plans/P-ANNUAL/deactivate",
	} {
		if _, err := paypalAPIURL(paypalTestConfig("http://127.0.0.1:8080"), badPath); err == nil {
			t.Errorf("paypalAPIURL accepted an unapproved API path %q", badPath)
		}
	}
}

func TestPayPalCheckoutReturnsApprovalURL(t *testing.T) {
	srv := mockPayPal(t, "SUCCESS")
	defer srv.Close()
	cfg := paypalTestConfig(srv.URL)
	url, plan, err := (paypalProvider{}).Checkout(context.Background(), cfg, "u1", "annual", 14)
	if err != nil {
		t.Fatalf("checkout: %v", err)
	}
	if url != "https://paypal/checkout/I-SUB123" || plan != "personal_annual" {
		t.Fatalf("checkout url=%q plan=%q", url, plan)
	}
}

func TestPayPalVerifyWebhook(t *testing.T) {
	body := []byte(`{"id":"WH-EVT-1","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-SUB123","custom_id":"u1","status":"ACTIVE","plan_id":"P-ANNUAL"}}`)
	header := http.Header{}
	for _, h := range []string{"PAYPAL-AUTH-ALGO", "PAYPAL-CERT-URL", "PAYPAL-TRANSMISSION-ID", "PAYPAL-TRANSMISSION-SIG", "PAYPAL-TRANSMISSION-TIME"} {
		header.Set(h, "x")
	}

	ok := mockPayPal(t, "SUCCESS")
	defer ok.Close()
	ev, err := (paypalProvider{}).VerifyWebhook(context.Background(), paypalTestConfig(ok.URL), header, body, time.Now())
	if err != nil {
		t.Fatalf("verify SUCCESS: %v", err)
	}
	if ev.ID != "WH-EVT-1" || ev.Type != "BILLING.SUBSCRIPTION.ACTIVATED" {
		t.Fatalf("verified event = %+v", ev)
	}

	bad := mockPayPal(t, "FAILURE")
	defer bad.Close()
	if _, err := (paypalProvider{}).VerifyWebhook(context.Background(), paypalTestConfig(bad.URL), header, body, time.Now()); err == nil {
		t.Fatal("FAILURE verdict accepted")
	}
}

func TestPayPalApplyWebhookUpsertsSubscription(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	// The period end must be in the future relative to the REAL clock, not to
	// `now`: IsCloudActive deliberately evaluates entitlement against
	// time.Now() (an entitlement that expires must actually expire), so a
	// hardcoded date turns this into a time bomb. It was pinned to
	// 2026-08-01 and began failing the moment that date passed.
	nextBilling := time.Now().UTC().AddDate(1, 0, 0).Format(time.RFC3339)
	raw := []byte(`{"id":"WH-EVT-1","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-SUB123","custom_id":"u1","status":"ACTIVE","plan_id":"P-ANNUAL","billing_info":{"next_billing_time":"` + nextBilling + `"}}}`)
	if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-EVT-1", Type: "BILLING.SUBSCRIPTION.ACTIVATED", Raw: raw}, now, nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %v/%v", ok, err)
	}
	if got.Provider != "paypal" || got.ProviderSubscription != "I-SUB123" || got.Status != "active" || got.Plan != "P-ANNUAL" || got.CurrentPeriodEnd.IsZero() {
		t.Fatalf("subscription = %+v", got)
	}
	// The entitlement seam treats it as active (provider-neutral).
	if active, err := IsCloudActive(context.Background(), Config{Billing: true}, store, AuthUser{ID: "u1"}); err != nil || !active {
		t.Fatalf("entitlement active=%v err=%v", active, err)
	}
}

func TestPayPalStatusMapping(t *testing.T) {
	cases := []struct {
		event, resource, want string
		ok                    bool
	}{
		{"BILLING.SUBSCRIPTION.ACTIVATED", "", "active", true},
		{"BILLING.SUBSCRIPTION.CANCELLED", "", "canceled", true},
		{"BILLING.SUBSCRIPTION.SUSPENDED", "", "past_due", true},
		{"PAYMENT.SALE.REFUNDED", "", "revoked", true},
		{"PAYMENT.SALE.REVERSED", "", "revoked", true},
		{"BILLING.SUBSCRIPTION.UPDATED", "ACTIVE", "active", true},
		{"BILLING.SUBSCRIPTION.UPDATED", "CANCELLED", "canceled", true},
		{"BILLING.SUBSCRIPTION.UPDATED", "PENDING", "", false},
		{"BILLING.SUBSCRIPTION.CREATED", "APPROVAL_PENDING", "", false},
		{"BILLING.SUBSCRIPTION.CREATED", "", "", false},
		{"BILLING.SUBSCRIPTION.CREATED", "ACTIVE", "active", true},
		{"CUSTOMER.SOMETHING.ELSE", "", "", false},
	}
	for _, c := range cases {
		got, ok := paypalSubscriptionStatus(c.event, c.resource)
		if got != c.want || ok != c.ok {
			t.Errorf("%s/%s => %q,%v want %q,%v", c.event, c.resource, got, ok, c.want, c.ok)
		}
	}
}

// TestPayPalCreatedEventGrantsNoAccess covers a payer who starts checkout and never
// approves it: PayPal still posts BILLING.SUBSCRIPTION.CREATED for the pending
// subscription, and that must not unlock the cloud tier.
func TestPayPalCreatedEventGrantsNoAccess(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	raw := []byte(`{"id":"WH-EVT-0","event_type":"BILLING.SUBSCRIPTION.CREATED","resource":{"id":"I-SUB123","custom_id":"u1","status":"APPROVAL_PENDING","plan_id":"P-ANNUAL"}}`)
	if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-EVT-0", Type: "BILLING.SUBSCRIPTION.CREATED", Raw: raw}, now, nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, ok, err := store.GetSubscription("u1"); err != nil || ok {
		t.Fatalf("pending subscription stored: ok=%v err=%v", ok, err)
	}
	if active, err := IsCloudActive(context.Background(), Config{Billing: true}, store, AuthUser{ID: "u1"}); err != nil || active {
		t.Fatalf("entitlement active=%v err=%v, want inactive for an unapproved subscription", active, err)
	}
}

func TestBillingCheckoutRoutesToPayPal(t *testing.T) {
	srv := mockPayPal(t, "SUCCESS")
	defer srv.Close()
	store := openTestStore(t)
	now := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "token:paypaluser", Provider: "token", Subject: "x", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := paypalTestConfig(srv.URL)
	cfg.AuthMode = "token"
	cfg.Token = "dev-token"
	cfg.Billing = true
	h := NewMux(cfg, store)

	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout?provider=paypal", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("paypal checkout status = %d body %q", rr.Code, rr.Body.String())
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(strings.NewReader(rr.Body.String())).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.URL != "https://paypal/checkout/I-SUB123" {
		t.Fatalf("checkout url = %q", out.URL)
	}

	// An unknown provider is a clean 400.
	bad := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout?provider=venmo", strings.NewReader(`{"interval":"annual"}`))
	bad.Header.Set("Authorization", "Bearer dev-token")
	bad.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, bad)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider status = %d", rr.Code)
	}
}

func TestVersionAdvertisesPaymentProviders(t *testing.T) {
	cfg := paypalTestConfig("https://api-m.sandbox.paypal.com")
	cfg.AuthMode = "token"
	cfg.Billing = true
	cfg.StripeSecretKey = "sk_test"
	cfg.StripePriceAnnual = "price_annual"
	h := NewMux(cfg, openTestStore(t))
	req := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var out VersionResponse
	if err := json.NewDecoder(strings.NewReader(rr.Body.String())).Decode(&out); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	has := map[string]bool{}
	for _, p := range out.PaymentProviders {
		has[p] = true
	}
	if !has["stripe"] || !has["paypal"] {
		t.Fatalf("payment providers = %v, want stripe+paypal", out.PaymentProviders)
	}
}

func TestPayPalRenewalSaleKeepsCloudActive(t *testing.T) {
	nextBilling := "2026-02-01T00:00:00Z"
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "A21AAtok"})
	})
	mux.HandleFunc("/v1/notifications/verify-webhook-signature", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"verification_status": "SUCCESS"})
	})
	mux.HandleFunc("/v1/billing/subscriptions/I-SUB123", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("subscription lookup method = %s, want GET", r.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":        "I-SUB123",
			"plan_id":   "P-MONTHLY",
			"status":    "ACTIVE",
			"custom_id": "u1",
			"billing_info": map[string]any{
				"next_billing_time": nextBilling,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	store := openTestStore(t)
	jan1 := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: jan1}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := paypalTestConfig(srv.URL)
	cfg.Billing = true
	h := NewMux(cfg, store)

	postWebhook := func(payload string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/paypal/webhook", strings.NewReader(payload))
		for _, k := range []string{"PAYPAL-AUTH-ALGO", "PAYPAL-CERT-URL", "PAYPAL-TRANSMISSION-ID", "PAYPAL-TRANSMISSION-SIG", "PAYPAL-TRANSMISSION-TIME"} {
			req.Header.Set(k, "x")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Subscribed Jan 1, next payment Feb 1.
	rr := postWebhook(`{
		"id":"WH-ACT-1",
		"create_time":"2026-01-01T12:00:00Z",
		"event_type":"BILLING.SUBSCRIPTION.ACTIVATED",
		"resource":{
			"id":"I-SUB123",
			"custom_id":"u1",
			"status":"ACTIVE",
			"plan_id":"P-MONTHLY",
			"billing_info":{"next_billing_time":"2026-02-01T00:00:00Z"}
		}
	}`)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("activated webhook status = %d body %q", rr.Code, rr.Body.String())
	}

	// First payment on Jan 1: PayPal sale object has resource.id = sale id,
	// billing_agreement_id = subscription id, no custom_id, no billing_info.
	rr = postWebhook(`{
		"id":"WH-SALE-1",
		"create_time":"2026-01-01T12:01:00Z",
		"event_type":"PAYMENT.SALE.COMPLETED",
		"resource":{
			"id":"80021663WS6826260",
			"billing_agreement_id":"I-SUB123",
			"state":"completed",
			"amount":{"total":"3.99","currency":"USD"}
		}
	}`)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("first sale webhook status = %d body %q", rr.Code, rr.Body.String())
	}

	// Second payment on Feb 1: PayPal advances next_billing_time to Mar 1.
	nextBilling = "2026-03-01T00:00:00Z"
	rr = postWebhook(`{
		"id":"WH-SALE-2",
		"create_time":"2026-02-01T12:00:00Z",
		"event_type":"PAYMENT.SALE.COMPLETED",
		"resource":{
			"id":"90021663WS6826261",
			"billing_agreement_id":"I-SUB123",
			"state":"completed",
			"amount":{"total":"3.99","currency":"USD"}
		}
	}`)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("second sale webhook status = %d body %q", rr.Code, rr.Body.String())
	}

	sub, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %v/%v", ok, err)
	}
	if sub.ProviderSubscription != "I-SUB123" {
		t.Fatalf("ProviderSubscription = %q, want I-SUB123", sub.ProviderSubscription)
	}
	wantEnd := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	if !sub.CurrentPeriodEnd.Equal(wantEnd) {
		t.Fatalf("CurrentPeriodEnd = %v, want %v", sub.CurrentPeriodEnd, wantEnd)
	}
	feb2 := time.Date(2026, time.February, 2, 0, 0, 0, 0, time.UTC)
	if !subscriptionCloudActive(sub, feb2) {
		t.Fatalf("Cloud inactive on Feb 2 after second payment: %+v", sub)
	}
}

func TestPayPalSaleWebhookDuplicateOutOfOrderStaleAndRetry(t *testing.T) {
	subFetches := 0
	failLookup := false
	nextBilling := "2026-02-01T00:00:00Z"
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "A21AAtok"})
	})
	mux.HandleFunc("/v1/notifications/verify-webhook-signature", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"verification_status": "SUCCESS"})
	})
	mux.HandleFunc("/v1/billing/subscriptions/I-SUB999", func(w http.ResponseWriter, _ *http.Request) {
		subFetches++
		if failLookup {
			http.Error(w, "paypal busy", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":        "I-SUB999",
			"plan_id":   "P-MONTHLY",
			"status":    "ACTIVE",
			"custom_id": "u1",
			"billing_info": map[string]any{
				"next_billing_time": nextBilling,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	store := openTestStore(t)
	jan1 := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: jan1}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := paypalTestConfig(srv.URL)
	cfg.Billing = true
	h := NewMux(cfg, store)

	post := func(payload string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/paypal/webhook", strings.NewReader(payload))
		for _, k := range []string{"PAYPAL-AUTH-ALGO", "PAYPAL-CERT-URL", "PAYPAL-TRANSMISSION-ID", "PAYPAL-TRANSMISSION-SIG", "PAYPAL-TRANSMISSION-TIME"} {
			req.Header.Set(k, "x")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Missing billing_agreement_id on a sale event must fail and never fall back to resource.id.
	if rr := post(`{"id":"WH-NOSUB","create_time":"2026-01-01T12:00:00Z","event_type":"PAYMENT.SALE.COMPLETED","resource":{"id":"SALE-ONLY"}}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("sale without billing_agreement_id status = %d, want 400", rr.Code)
	}

	// Out-of-order: PAYMENT.SALE.COMPLETED arrives before BILLING.SUBSCRIPTION.ACTIVATED,
	// and the first attempt fails talking to PayPal (503). It must NOT be marked seen so
	// PayPal's retry succeeds once PayPal recovers.
	failLookup = true
	firstSale := `{"id":"WH-SALE-FIRST","create_time":"2026-01-01T12:01:00Z","event_type":"PAYMENT.SALE.COMPLETED","resource":{"id":"SALE-1","billing_agreement_id":"I-SUB999"}}`
	if rr := post(firstSale); rr.Code != http.StatusBadGateway {
		t.Fatalf("transient PayPal failure status = %d, want 502", rr.Code)
	}
	failLookup = false
	if rr := post(firstSale); rr.Code != http.StatusNoContent {
		t.Fatalf("retried out-of-order first sale status = %d body %q", rr.Code, rr.Body.String())
	}
	sub, ok, err := store.GetSubscription("u1")
	if err != nil || !ok || sub.ProviderSubscription != "I-SUB999" || sub.Status != "active" || sub.Plan != "P-MONTHLY" {
		t.Fatalf("subscription after out-of-order first sale = %+v/%v/%v", sub, ok, err)
	}

	// Duplicate delivery of the exact same sale event id is deduped without hitting PayPal again.
	beforeFetches := subFetches
	if rr := post(firstSale); rr.Code != http.StatusNoContent {
		t.Fatalf("duplicate sale status = %d", rr.Code)
	}
	if subFetches != beforeFetches {
		t.Fatalf("duplicate sale called PayPal %d extra times", subFetches-beforeFetches)
	}

	// PAYMENT.SALE.DENIED must also key on billing_agreement_id, never resource.id.
	if rr := post(`{"id":"WH-DENIED-1","create_time":"2026-01-15T12:00:00Z","event_type":"PAYMENT.SALE.DENIED","resource":{"id":"SALE-DENIED","billing_agreement_id":"I-SUB999"}}`); rr.Code != http.StatusNoContent {
		t.Fatalf("sale denied status = %d body %q", rr.Code, rr.Body.String())
	}
	sub, _, _ = store.GetSubscription("u1")
	if sub.Status != "past_due" || sub.ProviderSubscription != "I-SUB999" {
		t.Fatalf("after PAYMENT.SALE.DENIED = %+v, want past_due on I-SUB999", sub)
	}

	// Late/stale sale event with an older create_time must not overwrite newer past_due state
	// or call PayPal.
	beforeFetches = subFetches
	if rr := post(`{"id":"WH-SALE-LATE","create_time":"2026-01-10T12:00:00Z","event_type":"PAYMENT.SALE.COMPLETED","resource":{"id":"SALE-OLD","billing_agreement_id":"I-SUB999"}}`); rr.Code != http.StatusNoContent {
		t.Fatalf("stale sale status = %d", rr.Code)
	}
	if subFetches != beforeFetches {
		t.Fatalf("stale sale called PayPal %d times", subFetches-beforeFetches)
	}
	sub, _, _ = store.GetSubscription("u1")
	if sub.Status != "past_due" {
		t.Fatalf("stale sale overwrote status to %q, want past_due", sub.Status)
	}
}

func TestPayPalCancelKeepsPaidTimeAndRefundEndsImmediately(t *testing.T) {
	srv := mockPayPal(t, "SUCCESS")
	defer srv.Close()

	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Now().UTC()
	if err := store.UpsertUser(User{ID: user.ID, Provider: "token", Subject: "x", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.UpsertUser(User{ID: "u-chargeback", Provider: "paypal", Subject: "u-chargeback", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser u-chargeback: %v", err)
	}
	cfg := paypalTestConfig(srv.URL)
	cfg.AuthMode = "token"
	cfg.Token = "dev-token"
	cfg.Billing = true
	h := NewMux(cfg, store)

	post := func(payload string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/paypal/webhook", strings.NewReader(payload))
		for _, k := range []string{"PAYPAL-AUTH-ALGO", "PAYPAL-CERT-URL", "PAYPAL-TRANSMISSION-ID", "PAYPAL-TRANSMISSION-SIG", "PAYPAL-TRANSMISSION-TIME"} {
			req.Header.Set(k, "x")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Paid for a year; period ends 10 months from now.
	periodEnd := now.AddDate(0, 10, 0).Truncate(time.Second)
	actTime := now.AddDate(0, -2, 0).Truncate(time.Second)
	cancelTime := now.Add(-time.Hour).Truncate(time.Second)
	refundTime := now.Truncate(time.Second)

	if rr := post(`{
		"id":"WH-ACT-YEAR",
		"create_time":"` + actTime.Format(time.RFC3339) + `",
		"event_type":"BILLING.SUBSCRIPTION.ACTIVATED",
		"resource":{
			"id":"I-YEAR-1",
			"custom_id":"` + user.ID + `",
			"status":"ACTIVE",
			"plan_id":"P-ANNUAL",
			"billing_info":{"next_billing_time":"` + periodEnd.Format(time.RFC3339) + `"}
		}
	}`); rr.Code != http.StatusNoContent {
		t.Fatalf("activate status = %d body %q", rr.Code, rr.Body.String())
	}

	// Cancel after two months: PayPal sends CANCELLED without a next_billing_time.
	if rr := post(`{
		"id":"WH-CANCEL-YEAR",
		"create_time":"` + cancelTime.Format(time.RFC3339) + `",
		"event_type":"BILLING.SUBSCRIPTION.CANCELLED",
		"resource":{
			"id":"I-YEAR-1",
			"status":"CANCELLED",
			"plan_id":"P-ANNUAL"
		}
	}`); rr.Code != http.StatusNoContent {
		t.Fatalf("cancel status = %d body %q", rr.Code, rr.Body.String())
	}

	sub, ok, err := store.GetSubscription(user.ID)
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %v/%v", ok, err)
	}
	if sub.Status != "canceled" || !sub.CurrentPeriodEnd.Equal(periodEnd) {
		t.Fatalf("canceled sub = %+v, want status=canceled and CurrentPeriodEnd=%v", sub, periodEnd)
	}
	if !subscriptionCloudActive(sub, now) {
		t.Fatalf("canceled subscription with 10 months left should stay active: %+v", sub)
	}
	if subscriptionCloudActive(sub, periodEnd.Add(time.Second)) {
		t.Fatalf("canceled subscription should stop after period end: %+v", sub)
	}

	// GET /v1/billing/status must tell the app BOTH canceled and paid-until, and active=true.
	statusReq := httptest.NewRequest(http.MethodGet, "/v1/billing/status", nil)
	statusReq.Header.Set("Authorization", "Bearer dev-token")
	statusRR := httptest.NewRecorder()
	h.ServeHTTP(statusRR, statusReq)
	if statusRR.Code != http.StatusOK {
		t.Fatalf("billing status code = %d body %q", statusRR.Code, statusRR.Body.String())
	}
	var bs struct {
		Status           string `json:"status"`
		CurrentPeriodEnd string `json:"currentPeriodEnd"`
		Active           bool   `json:"active"`
	}
	if err := json.Unmarshal(statusRR.Body.Bytes(), &bs); err != nil {
		t.Fatalf("decode billing status: %v", err)
	}
	if bs.Status != "canceled" || bs.CurrentPeriodEnd != periodEnd.Format(time.RFC3339) || !bs.Active {
		t.Fatalf("billing status = %+v, want canceled, %s, active=true", bs, periodEnd.Format(time.RFC3339))
	}

	// Refund ends Cloud immediately even with paid time remaining.
	if rr := post(`{
		"id":"WH-REFUND-1",
		"create_time":"` + refundTime.Format(time.RFC3339) + `",
		"event_type":"PAYMENT.SALE.REFUNDED",
		"resource":{
			"id":"REFUND-1",
			"billing_agreement_id":"I-YEAR-1"
		}
	}`); rr.Code != http.StatusNoContent {
		t.Fatalf("refund webhook status = %d body %q", rr.Code, rr.Body.String())
	}
	sub, _, _ = store.GetSubscription(user.ID)
	if sub.Status != "revoked" {
		t.Fatalf("after refund status = %q, want revoked", sub.Status)
	}
	if subscriptionCloudActive(sub, now) {
		t.Fatalf("refunded subscription must end immediately: %+v", sub)
	}

	// Chargeback/reversal also ends Cloud immediately.
	if err := store.PutSubscription(Subscription{
		UserID:               "u-chargeback",
		Provider:             "paypal",
		ProviderCustomer:     "u-chargeback",
		ProviderSubscription: "I-CB-1",
		Status:               "active",
		Plan:                 "P-ANNUAL",
		CurrentPeriodEnd:     periodEnd,
		UpdatedAt:            actTime,
		LastEventAt:          actTime,
	}); err != nil {
		t.Fatalf("PutSubscription chargeback user: %v", err)
	}
	if rr := post(`{
		"id":"WH-REVERSED-1",
		"create_time":"` + refundTime.Format(time.RFC3339) + `",
		"event_type":"PAYMENT.SALE.REVERSED",
		"resource":{
			"id":"REV-1",
			"billing_agreement_id":"I-CB-1"
		}
	}`); rr.Code != http.StatusNoContent {
		t.Fatalf("reversed webhook status = %d body %q", rr.Code, rr.Body.String())
	}
	cbSub, _, _ := store.GetSubscription("u-chargeback")
	if cbSub.Status != "revoked" || subscriptionCloudActive(cbSub, now) {
		t.Fatalf("chargeback subscription = %+v, want revoked and inactive", cbSub)
	}
}

func TestPayPalUnpaidPendingAndBoundedEndDate(t *testing.T) {
	now := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)
	fetchedEnd := now.AddDate(0, 1, 0)

	t.Run("unpaid pending and approved events grant no access", func(t *testing.T) {
		for _, tc := range []struct {
			name, eventType, raw string
		}{
			{
				name:      "created approved before activation",
				eventType: "BILLING.SUBSCRIPTION.CREATED",
				raw:       `{"id":"WH-APP-1","create_time":"2026-07-01T12:00:00Z","event_type":"BILLING.SUBSCRIPTION.CREATED","resource":{"id":"I-P1","custom_id":"u1","status":"APPROVED","plan_id":"P-MONTHLY"}}`,
			},
			{
				name:      "activated with approval_pending status",
				eventType: "BILLING.SUBSCRIPTION.ACTIVATED",
				raw:       `{"id":"WH-ACT-PEND","create_time":"2026-07-01T12:00:00Z","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-P2","custom_id":"u1","status":"APPROVAL_PENDING","plan_id":"P-MONTHLY"}}`,
			},
			{
				name:      "pending sale webhook",
				eventType: "PAYMENT.SALE.PENDING",
				raw:       `{"id":"WH-SALE-PEND","create_time":"2026-07-01T12:00:00Z","event_type":"PAYMENT.SALE.PENDING","resource":{"id":"SALE-1","billing_agreement_id":"I-P3","state":"pending"}}`,
			},
			{
				name:      "sale completed webhook with pending state",
				eventType: "PAYMENT.SALE.COMPLETED",
				raw:       `{"id":"WH-SALE-NOTDONE","create_time":"2026-07-01T12:00:00Z","event_type":"PAYMENT.SALE.COMPLETED","resource":{"id":"SALE-2","billing_agreement_id":"I-P4","state":"pending"}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				store := openTestStore(t)
				if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
					t.Fatal(err)
				}
				if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "id", Type: tc.eventType, Raw: []byte(tc.raw)}, now, nil); err != nil {
					t.Fatalf("ApplyWebhook: %v", err)
				}
				if sub, ok, err := store.GetSubscription("u1"); err != nil {
					t.Fatal(err)
				} else if ok && subscriptionCloudActive(sub, now) {
					t.Fatalf("expected no cloud access for %s, got %+v", tc.name, sub)
				}
			})
		}
	})

	t.Run("subscription payment failed marks past_due without granting access", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"id":"WH-PAY-FAIL","create_time":"2026-07-01T12:00:00Z","event_type":"BILLING.SUBSCRIPTION.PAYMENT.FAILED","resource":{"id":"I-FAIL-1","custom_id":"u1","status":"ACTIVE","plan_id":"P-MONTHLY"}}`)
		if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-PAY-FAIL", Type: "BILLING.SUBSCRIPTION.PAYMENT.FAILED", Raw: raw}, now, nil); err != nil {
			t.Fatalf("ApplyWebhook: %v", err)
		}
		sub, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription = %v/%v", ok, err)
		}
		if sub.Status != "past_due" || subscriptionCloudActive(sub, now) {
			t.Fatalf("after BILLING.SUBSCRIPTION.PAYMENT.FAILED = %+v, want past_due and inactive", sub)
		}
	})

	t.Run("activated without next_billing_time gets bounded end date when API unconfigured", func(t *testing.T) {
		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"id":"WH-ACT-NOEND","create_time":"2026-07-01T12:00:00Z","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-NOEND","custom_id":"u1","status":"ACTIVE","plan_id":"P-MONTHLY"}}`)
		if err := (paypalProvider{}).ApplyWebhook(context.Background(), Config{}, store, WebhookEvent{ID: "WH-ACT-NOEND", Type: "BILLING.SUBSCRIPTION.ACTIVATED", Raw: raw}, now, nil); err != nil {
			t.Fatalf("ApplyWebhook: %v", err)
		}
		sub, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription = %v/%v", ok, err)
		}
		if sub.Status != "active" || sub.CurrentPeriodEnd.IsZero() {
			t.Fatalf("expected active subscription with non-zero CurrentPeriodEnd, got %+v", sub)
		}
		if !subscriptionCloudActive(sub, now) {
			t.Fatalf("expected active right after activation: %+v", sub)
		}
		if subscriptionCloudActive(sub, sub.CurrentPeriodEnd.Add(time.Second)) {
			t.Fatalf("expected inactive after CurrentPeriodEnd %v: %+v", sub.CurrentPeriodEnd, sub)
		}
	})

	t.Run("activated without next_billing_time fetches next_billing_time from PayPal when API configured", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "A21AAtok"})
		})
		mux.HandleFunc("/v1/billing/subscriptions/I-API-END", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "I-API-END",
				"plan_id":   "P-MONTHLY",
				"status":    "ACTIVE",
				"custom_id": "u1",
				"billing_info": map[string]any{
					"next_billing_time": fetchedEnd.Format(time.RFC3339),
				},
			})
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		store := openTestStore(t)
		if err := store.UpsertUser(User{ID: "u1", Provider: "paypal", Subject: "u1", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"id":"WH-ACT-API","create_time":"2026-07-01T12:00:00Z","event_type":"BILLING.SUBSCRIPTION.ACTIVATED","resource":{"id":"I-API-END","custom_id":"u1","status":"ACTIVE","plan_id":"P-MONTHLY"}}`)
		if err := (paypalProvider{}).ApplyWebhook(context.Background(), paypalTestConfig(srv.URL), store, WebhookEvent{ID: "WH-ACT-API", Type: "BILLING.SUBSCRIPTION.ACTIVATED", Raw: raw}, now, nil); err != nil {
			t.Fatalf("ApplyWebhook: %v", err)
		}
		sub, ok, err := store.GetSubscription("u1")
		if err != nil || !ok {
			t.Fatalf("GetSubscription = %v/%v", ok, err)
		}
		if sub.Status != "active" || !sub.CurrentPeriodEnd.Equal(fetchedEnd) {
			t.Fatalf("got %+v, want active until %v", sub, fetchedEnd)
		}
	})
}
