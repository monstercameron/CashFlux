// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCheckoutAllowedMatrix(t *testing.T) {
	now := time.Now().UTC()

	cases := []struct {
		name string
		sub  *Subscription
		want bool
	}{
		{name: "no subscription", sub: nil, want: true},
		{name: "active", sub: &Subscription{Status: "active", CurrentPeriodEnd: now.Add(time.Hour)}, want: false},
		{name: "trialing", sub: &Subscription{Status: "trialing", TrialEnd: now.Add(time.Hour)}, want: false},
		{name: "past_due", sub: &Subscription{Status: "past_due", CurrentPeriodEnd: now.Add(-time.Hour)}, want: false},
		{name: "canceled still in paid period", sub: &Subscription{Status: "canceled", CurrentPeriodEnd: now.Add(time.Hour)}, want: false},
		{name: "canceled ended without trial", sub: &Subscription{Status: "canceled", CurrentPeriodEnd: now.Add(-time.Hour)}, want: true},
		{name: "canceled ended after trial", sub: &Subscription{Status: "canceled", TrialEnd: now.Add(-24 * time.Hour)}, want: true},
		{name: "canceled before trial end without paid time", sub: &Subscription{Status: "canceled", TrialEnd: now.Add(24 * time.Hour)}, want: true},
		{name: "incomplete_expired", sub: &Subscription{Status: "incomplete_expired"}, want: true},
		{name: "incomplete_expired after trial", sub: &Subscription{Status: "incomplete_expired", TrialEnd: now.Add(-24 * time.Hour)}, want: true},
		{name: "revoked", sub: &Subscription{Status: "revoked", TrialEnd: now.Add(-24 * time.Hour)}, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			userID := "u-matrix"
			if err := store.UpsertUser(User{ID: userID, Provider: "test", Subject: userID, CreatedAt: now}); err != nil {
				t.Fatalf("UpsertUser: %v", err)
			}
			if tc.sub != nil {
				sub := *tc.sub
				sub.UserID = userID
				if sub.Provider == "" {
					sub.Provider = "stripe"
				}
				if sub.ProviderCustomer == "" {
					sub.ProviderCustomer = "cus_m"
				}
				if sub.ProviderSubscription == "" {
					sub.ProviderSubscription = "sub_m"
				}
				if sub.Plan == "" {
					sub.Plan = planAnnual
				}
				sub.UpdatedAt = now
				if err := store.PutSubscription(sub); err != nil {
					t.Fatalf("PutSubscription: %v", err)
				}
			}
			got, reason, err := checkoutAllowed(store, userID)
			if err != nil {
				t.Fatalf("checkoutAllowed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("checkoutAllowed(%s) = %v (%q), want %v", tc.name, got, reason, tc.want)
			}
		})
	}
}

// TestStripeTrialEndToResubscribeAndExportLifecycle exercises the full flow
// against a stand-in Stripe server: first checkout with trial, webhook to
// trialing, data saved, trial ended, data still intact and exportable,
// returning paid checkout without a second trial (HTTP, gRPC, and Wire),
// managing via portal, and canceling again without regaining trial eligibility.
func TestStripeTrialEndToResubscribeAndExportLifecycle(t *testing.T) {
	var checkoutForms []url.Values
	var portalForms []url.Values
	stripeSubs := map[string]map[string]any{}

	fakeStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm checkout: %v", err)
			}
			form := make(url.Values, len(r.PostForm))
			for k, v := range r.PostForm {
				form[k] = append([]string(nil), v...)
			}
			checkoutForms = append(checkoutForms, form)
			_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session/live"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/billing_portal/sessions":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm portal: %v", err)
			}
			form := make(url.Values, len(r.PostForm))
			for k, v := range r.PostForm {
				form[k] = append([]string(nil), v...)
			}
			portalForms = append(portalForms, form)
			_, _ = w.Write([]byte(`{"url":"https://billing.stripe.test/portal/live"}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/subscriptions/"):
			id := strings.TrimPrefix(r.URL.Path, "/subscriptions/")
			sub, ok := stripeSubs[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"message":"no such subscription"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(sub)
		case r.Method == http.MethodGet && r.URL.Path == "/subscriptions":
			_, _ = w.Write([]byte(`{"data":[],"has_more":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fakeStripe.Close()

	cfg := Config{
		AuthMode:              "oauth",
		SessionKey:            "0123456789abcdef0123456789abcdef",
		DevMode:               true,
		Billing:               true,
		StripeAPIBaseURL:      fakeStripe.URL,
		StripeSecretKey:       "sk_test_standin",
		StripeWebhookSecret:   "whsec_standin",
		StripePriceAnnual:     "price_annual",
		StripePriceMonthly:    "price_monthly",
		StripeSuccessURL:      "https://app.example.test/settings/cloud?billing=success",
		StripeCancelURL:       "https://app.example.test/settings/cloud?billing=cancel",
		StripePortalReturnURL: "https://app.example.test/settings/cloud",
		AppOrigin:             "*",
	}
	_, srv, store, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Second)
	userID := "life-user"
	if err := store.UpsertUser(User{ID: userID, Provider: "github", Subject: userID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	token := signedInAs(t, cfg, store, userID, time.Hour)
	mux := NewMux(cfg, store)

	sendWebhook := func(event string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader([]byte(event)))
		req.Header.Set(stripeSignatureHeader, testStripeSignature(t, []byte(event), cfg.StripeWebhookSecret, time.Now().UTC()))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("webhook status = %d body = %q", rr.Code, rr.Body.String())
		}
	}
	httpPost := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	getStatus := func() backendrpc.GetBillingStatusResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/billing/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status endpoint = %d body = %q", rr.Code, rr.Body.String())
		}
		var out backendrpc.GetBillingStatusResponse
		if err := json.NewDecoder(rr.Body).Decode(&out); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		return out
	}

	// 1. First checkout gets the 14-day trial.
	if rr := httpPost("/v1/billing/checkout", `{"interval":"annual"}`); rr.Code != http.StatusOK {
		t.Fatalf("first checkout = %d body = %q", rr.Code, rr.Body.String())
	}
	if len(checkoutForms) != 1 || checkoutForms[0].Get("subscription_data[trial_period_days]") != "14" {
		t.Fatalf("first checkout form = %+v, want trial_period_days=14", checkoutForms)
	}

	// 2. Stand-in sends trial webhooks.
	trialEnd := now.Add(14 * 24 * time.Hour)
	stripeSubs["sub_trial"] = map[string]any{
		"id":                 "sub_trial",
		"customer":           "cus_life",
		"status":             "trialing",
		"trial_end":          trialEnd.Unix(),
		"current_period_end": trialEnd.Unix(),
		"metadata":           map[string]string{"user_id": userID, "plan": planAnnual},
	}
	sendWebhook(`{"id":"evt_1","type":"checkout.session.completed","created":` + jsonInt(now.Unix()) + `,"data":{"object":{"customer":"cus_life","subscription":"sub_trial","client_reference_id":"` + userID + `","payment_status":"no_payment_required","metadata":{"user_id":"` + userID + `","plan":"personal_annual"}}}}`)
	if st := getStatus(); st.Status != "trialing" || !st.Active {
		t.Fatalf("status during trial = %+v", st)
	}

	// 3. User saves household data.
	if err := store.PutWorkspace(Workspace{ID: "ws-life", UserID: userID, Name: "Family", UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutSnapshot(Snapshot{UserID: userID, WorkspaceID: "ws-life", Dataset: []byte(`{"encrypted":"payload"}`), Version: 1, UpdatedAt: now}, 1<<20, 5); err != nil {
		t.Fatal(err)
	}

	// 4. Trial ends without payment.
	endedAt := now.Add(time.Second)
	stripeSubs["sub_trial"]["status"] = "canceled"
	stripeSubs["sub_trial"]["ended_at"] = endedAt.Unix()
	stripeSubs["sub_trial"]["current_period_end"] = endedAt.Unix()
	sendWebhook(`{"id":"evt_2","type":"customer.subscription.deleted","created":` + jsonInt(endedAt.Unix()) + `,"data":{"object":{"id":"sub_trial","customer":"cus_life","status":"canceled","trial_end":` + jsonInt(now.Add(-time.Hour).Unix()) + `,"ended_at":` + jsonInt(endedAt.Unix()) + `,"current_period_end":` + jsonInt(endedAt.Unix()) + `,"metadata":{"user_id":"` + userID + `","plan":"personal_annual"}}}}`)
	if st := getStatus(); st.Status != "canceled" || st.Active {
		t.Fatalf("status after trial ended = %+v", st)
	}
	if active, err := IsCloudActive(context.Background(), cfg, store, AuthUser{ID: userID}); err != nil || active {
		t.Fatalf("IsCloudActive after trial ended = %v/%v, want false", active, err)
	}

	// 5. Data is kept and exportable over both HTTP and Wire.
	expReq := httptest.NewRequest(http.MethodGet, "/v1/account/export", nil)
	expReq.Header.Set("Authorization", "Bearer "+token)
	expRR := httptest.NewRecorder()
	mux.ServeHTTP(expRR, expReq)
	if expRR.Code != http.StatusOK || !strings.Contains(expRR.Body.String(), "ws-life") || !strings.Contains(expRR.Body.String(), "Family") {
		t.Fatalf("HTTP export after trial ended = %d body = %q", expRR.Code, expRR.Body.String())
	}
	ac := accountrpc.NewClient(srv.URL, func() string { return token })
	wireExp, err := ac.ExportAccount(context.Background(), backendrpc.ExportAccountRequest{})
	if err != nil || len(wireExp.Workspaces) != 1 || wireExp.Workspaces[0].ID != "ws-life" || len(wireExp.Snapshots) != 1 {
		t.Fatalf("Wire export after trial ended = %+v err = %v", wireExp, err)
	}

	// 6. Returning user pays from day 1 over HTTP, gRPC, and Wire — no second trial.
	if rr := httpPost("/v1/billing/checkout", `{"interval":"monthly"}`); rr.Code != http.StatusOK {
		t.Fatalf("returning HTTP checkout = %d body = %q", rr.Code, rr.Body.String())
	}
	if got := checkoutForms[len(checkoutForms)-1]; got.Get("subscription_data[trial_period_days]") != "" || got.Get("metadata[subscription_status]") != "active" {
		t.Fatalf("returning HTTP checkout form = %+v, want no trial and active metadata", got)
	}
	grpcSvc := newBillingService(store, cfg)
	if _, err := grpcSvc.CreateCheckoutSession(ContextWithAuthUser(context.Background(), AuthUser{ID: userID}), backendrpc.CreateCheckoutSessionRequest{Plan: "monthly"}); err != nil {
		t.Fatalf("returning gRPC checkout = %v", err)
	}
	if got := checkoutForms[len(checkoutForms)-1]; got.Get("subscription_data[trial_period_days]") != "" {
		t.Fatalf("returning gRPC checkout sent trial_period_days = %q", got.Get("subscription_data[trial_period_days]"))
	}
	if _, err := ac.CreateCheckoutSession(context.Background(), backendrpc.CreateCheckoutSessionRequest{Plan: "annual"}); err != nil {
		t.Fatalf("returning Wire checkout = %v", err)
	}
	if got := checkoutForms[len(checkoutForms)-1]; got.Get("subscription_data[trial_period_days]") != "" {
		t.Fatalf("returning Wire checkout sent trial_period_days = %q", got.Get("subscription_data[trial_period_days]"))
	}

	// 7. Paid resubscription activates sub_paid (no trial_end from Stripe), yet TrialEnd is retained.
	paidStart := now.Add(2 * time.Second)
	paidEnd := now.Add(30 * 24 * time.Hour)
	stripeSubs["sub_paid"] = map[string]any{
		"id":                 "sub_paid",
		"customer":           "cus_life",
		"status":             "active",
		"current_period_end": paidEnd.Unix(),
		"metadata":           map[string]string{"user_id": userID, "plan": planMonthly},
	}
	sendWebhook(`{"id":"evt_3","type":"checkout.session.completed","created":` + jsonInt(paidStart.Unix()) + `,"data":{"object":{"customer":"cus_life","subscription":"sub_paid","client_reference_id":"` + userID + `","payment_status":"paid","metadata":{"user_id":"` + userID + `","plan":"personal_monthly"}}}}`)
	if st := getStatus(); st.Status != "active" || !st.Active {
		t.Fatalf("status after paid resubscribe = %+v", st)
	}
	stored, ok, err := store.GetSubscription(userID)
	if err != nil || !ok || stored.TrialEnd.IsZero() {
		t.Fatalf("after paid resubscribe, TrialEnd was lost: %+v ok=%v err=%v", stored, ok, err)
	}

	// 8. Active subscriber cannot start a second checkout, and can open portal to manage/end.
	if rr := httpPost("/v1/billing/checkout", `{"interval":"annual"}`); rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("active checkout = %d body = %q, want 412", rr.Code, rr.Body.String())
	}
	if _, err := grpcSvc.CreateCheckoutSession(ContextWithAuthUser(context.Background(), AuthUser{ID: userID}), backendrpc.CreateCheckoutSessionRequest{Plan: "annual"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("active gRPC checkout = %v, want PermissionDenied", err)
	}
	if rr := httpPost("/v1/billing/portal", `{}`); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "billing.stripe.test/portal/live") {
		t.Fatalf("active portal = %d body = %q", rr.Code, rr.Body.String())
	}
	if len(portalForms) != 1 || portalForms[0].Get("customer") != "cus_life" {
		t.Fatalf("portal form = %+v", portalForms)
	}

	// 9. Second cancellation + third checkout still grants no trial.
	cancel2 := now.Add(3 * time.Second)
	stripeSubs["sub_paid"]["status"] = "canceled"
	stripeSubs["sub_paid"]["ended_at"] = cancel2.Unix()
	stripeSubs["sub_paid"]["current_period_end"] = cancel2.Unix()
	sendWebhook(`{"id":"evt_4","type":"customer.subscription.deleted","created":` + jsonInt(cancel2.Unix()) + `,"data":{"object":{"id":"sub_paid","customer":"cus_life","status":"canceled","ended_at":` + jsonInt(cancel2.Unix()) + `,"current_period_end":` + jsonInt(cancel2.Unix()) + `,"metadata":{"user_id":"` + userID + `","plan":"personal_monthly"}}}}`)
	if rr := httpPost("/v1/billing/checkout", `{"interval":"annual"}`); rr.Code != http.StatusOK {
		t.Fatalf("third checkout = %d body = %q", rr.Code, rr.Body.String())
	}
	if got := checkoutForms[len(checkoutForms)-1]; got.Get("subscription_data[trial_period_days]") != "" {
		t.Fatalf("third checkout unexpectedly re-granted trial: %+v", got)
	}
}

func TestPayPalCheckoutRefusesReturningSubscriberWithoutNonTrialPlan(t *testing.T) {
	paypalCalled := false
	fakePayPal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paypalCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fakePayPal.Close()

	store := openTestStore(t)
	now := time.Now().UTC()
	user := authUserFromToken("dev-token")
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutSubscription(Subscription{
		UserID:               user.ID,
		Provider:             "paypal",
		ProviderCustomer:     user.ID,
		ProviderSubscription: "I-OLD",
		Status:               "canceled",
		Plan:                 planAnnual,
		TrialEnd:             now.Add(-24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := paypalTestConfig(fakePayPal.URL)
	cfg.AuthMode = "token"
	cfg.Token = "dev-token"
	cfg.Billing = true
	h := NewMux(cfg, store)

	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout?provider=paypal", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("paypal returning checkout = %d body = %q, want 412", rr.Code, rr.Body.String())
	}
	if paypalCalled {
		t.Fatal("paypal was called for a returning user on a trial-bearing plan")
	}
	if !strings.Contains(strings.ToLower(rr.Body.String()), "paypal") {
		t.Fatalf("expected clear paypal refusal message, got %q", rr.Body.String())
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
