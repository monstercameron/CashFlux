// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

func TestStripeCheckoutSendsTrialDaysOnlyForFirstTimeAccount(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	newUser := authUserFromToken("dev-token")
	seedSyncUser(t, store, newUser.ID, now)

	var gotForms []url.Values
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		gotForms = append(gotForms, r.PostForm)
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session"}`))
	}))
	defer stripe.Close()

	cfg := Config{
		AuthMode:          "token",
		Token:             "dev-token",
		Billing:           true,
		StripeAPIBaseURL:  stripe.URL,
		StripeSecretKey:   "sk_test",
		StripePriceAnnual: "price_annual",
		StripeSuccessURL:  "https://cashflux.example.com/success",
		StripeCancelURL:   "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)

	// New account: receives the promised 14-day trial from cloudoffer.Current().
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("new account checkout status = %d body %q", rr.Code, rr.Body.String())
	}
	if len(gotForms) != 1 {
		t.Fatalf("stripe calls = %d, want 1", len(gotForms))
	}
	if got := gotForms[0].Get("subscription_data[trial_period_days]"); got != "14" {
		t.Fatalf("trial_period_days = %q, want 14", got)
	}
	if got := gotForms[0].Get("metadata[subscription_status]"); got != "trialing" {
		t.Fatalf("metadata[subscription_status] = %q, want trialing", got)
	}

	// Account that already had a trial gets 0 trial days and no trial_period_days param.
	if err := store.UpsertUser(User{ID: "u-had-trial", Provider: "github", Subject: "u-had-trial", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               "u-had-trial",
		ProviderCustomer:     "cus_prev",
		ProviderSubscription: "sub_prev",
		Status:               "canceled",
		Plan:                 planAnnual,
		TrialEnd:             now.Add(-24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	days, err := checkoutTrialDays(store, "u-had-trial", cloudoffer.Current())
	if err != nil || days != 0 {
		t.Fatalf("checkoutTrialDays for prior trial = %d/%v, want 0/nil", days, err)
	}
	if _, _, err := (stripeProvider{}).Checkout(context.Background(), cfg, "u-had-trial", "annual", days); err != nil {
		t.Fatalf("stripe checkout without trial: %v", err)
	}
	if len(gotForms) != 2 {
		t.Fatalf("stripe calls = %d, want 2", len(gotForms))
	}
	if got := gotForms[1].Get("subscription_data[trial_period_days]"); got != "" {
		t.Fatalf("prior-trial checkout sent trial_period_days = %q, want empty", got)
	}
	if got := gotForms[1].Get("metadata[subscription_status]"); got != "active" {
		t.Fatalf("prior-trial metadata[subscription_status] = %q, want active", got)
	}
}

func TestStripeCheckoutSessionCompletedDoesNotInventTrial(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	event := stripeEvent{
		ID:      "evt_paid_1",
		Created: now.Unix(),
		Type:    "checkout.session.completed",
	}
	event.Data.Object = json.RawMessage(`{
		"customer":"cus_paid",
		"subscription":"sub_paid",
		"client_reference_id":"u1",
		"payment_status":"paid",
		"metadata":{"plan":"personal_annual"}
	}`)
	if err := applyStripeEvent(store, event, now, nil); err != nil {
		t.Fatalf("applyStripeEvent: %v", err)
	}
	sub, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %v/%v", ok, err)
	}
	if sub.Status != "active" {
		t.Fatalf("paid checkout session stored status %q, want active (not trialing)", sub.Status)
	}
}

func TestVerifyBillingOfferStripeChecksAmountCurrencyIntervalAndRefusesSales(t *testing.T) {
	annualPrice := map[string]any{
		"id": "price_annual", "active": true, "currency": "usd", "unit_amount": 3499,
		"recurring": map[string]any{"interval": "year", "interval_count": 1},
	}
	monthlyPrice := map[string]any{
		"id": "price_monthly", "active": true, "currency": "usd", "unit_amount": 399,
		"recurring": map[string]any{"interval": "month", "interval_count": 1},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/prices/price_annual", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(annualPrice)
	})
	mux.HandleFunc("/prices/price_monthly", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(monthlyPrice)
	})
	mux.HandleFunc("/checkout/sessions", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/ok"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	baseCfg := func(logBuf *bytes.Buffer) Config {
		return Config{
			AuthMode:           "token",
			Token:              "dev-token",
			Billing:            true,
			StripeAPIBaseURL:   srv.URL,
			StripeSecretKey:    "sk_test",
			StripePriceAnnual:  "price_annual",
			StripePriceMonthly: "price_monthly",
			StripeSuccessURL:   "https://app/success",
			StripeCancelURL:    "https://app/cancel",
			Logger:             slog.New(slog.NewTextHandler(logBuf, nil)),
		}
	}

	// Matching offer passes cleanly.
	var okLog bytes.Buffer
	okCfg := VerifyBillingOfferAtStartup(context.Background(), baseCfg(&okLog))
	if len(okCfg.BillingOfferErrors) != 0 {
		t.Fatalf("matching Stripe offer failed: %+v", okCfg.BillingOfferErrors)
	}
	if got := okCfg.ConfiguredPaymentProviders(); len(got) != 1 || got[0] != "stripe" {
		t.Fatalf("ConfiguredPaymentProviders = %v, want [stripe]", got)
	}

	cases := []struct {
		name   string
		mutate func()
		reset  func()
		want   string
	}{
		{
			name:   "wrong amount",
			mutate: func() { annualPrice["unit_amount"] = 3999 },
			reset:  func() { annualPrice["unit_amount"] = 3499 },
			want:   "amount is 3999",
		},
		{
			name:   "wrong currency",
			mutate: func() { annualPrice["currency"] = "eur" },
			reset:  func() { annualPrice["currency"] = "usd" },
			want:   `currency is "eur"`,
		},
		{
			name:   "wrong interval",
			mutate: func() { annualPrice["recurring"] = map[string]any{"interval": "month", "interval_count": 1} },
			reset:  func() { annualPrice["recurring"] = map[string]any{"interval": "year", "interval_count": 1} },
			want:   "interval is 1 month",
		},
		{
			name: "wrong price trial days",
			mutate: func() {
				monthlyPrice["recurring"] = map[string]any{"interval": "month", "interval_count": 1, "trial_period_days": 30}
			},
			reset: func() { monthlyPrice["recurring"] = map[string]any{"interval": "month", "interval_count": 1} },
			want:  "trial is 30 days",
		},
		{
			name:   "inactive price",
			mutate: func() { monthlyPrice["active"] = false },
			reset:  func() { monthlyPrice["active"] = true },
			want:   "is inactive",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.mutate()
			defer tc.reset()

			var logBuf bytes.Buffer
			cfg := VerifyBillingOfferAtStartup(context.Background(), baseCfg(&logBuf))
			if msg := cfg.BillingOfferErrors["stripe"]; !strings.Contains(msg, tc.want) {
				t.Fatalf("BillingOfferErrors[stripe] = %q, want substring %q", msg, tc.want)
			}
			if !strings.Contains(strings.ReplaceAll(logBuf.String(), `\"`, `"`), tc.want) {
				t.Fatalf("startup log = %q, want substring %q", logBuf.String(), tc.want)
			}
			if got := cfg.ConfiguredPaymentProviders(); len(got) != 0 {
				t.Fatalf("mismatched provider still advertised: %v", got)
			}

			// Checkout refuses to sell when startup offer verification failed.
			store := openTestStore(t)
			user := authUserFromToken("dev-token")
			seedSyncUser(t, store, user.ID, time.Now().UTC())
			h := NewMux(cfg, store)
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"annual"}`))
			req.Header.Set("Authorization", "Bearer dev-token")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusPreconditionFailed {
				t.Fatalf("checkout status = %d body %q, want 412", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestVerifyBillingOfferPayPalChecksAmountCurrencyIntervalAndTrial(t *testing.T) {
	makePlan := func(id, unit, price, curr string, includeTrial bool, trialDays int, trialPrice string) map[string]any {
		var cycles []map[string]any
		seq := 1
		if includeTrial {
			cycles = append(cycles, map[string]any{
				"tenure_type":  "TRIAL",
				"sequence":     seq,
				"total_cycles": 1,
				"frequency":    map[string]any{"interval_unit": "DAY", "interval_count": trialDays},
				"pricing_scheme": map[string]any{
					"fixed_price": map[string]any{"value": trialPrice, "currency_code": curr},
				},
			})
			seq++
		}
		cycles = append(cycles, map[string]any{
			"tenure_type":  "REGULAR",
			"sequence":     seq,
			"total_cycles": 0,
			"frequency":    map[string]any{"interval_unit": unit, "interval_count": 1},
			"pricing_scheme": map[string]any{
				"fixed_price": map[string]any{"value": price, "currency_code": curr},
			},
		})
		return map[string]any{"id": id, "status": "ACTIVE", "billing_cycles": cycles}
	}

	annualPlan := makePlan("P-ANNUAL", "YEAR", "34.99", "USD", true, 14, "0")
	monthlyPlan := makePlan("P-MONTHLY", "MONTH", "3.99", "USD", true, 14, "0")

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/oauth2/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "A21AAtok"})
	})
	mux.HandleFunc("/v1/billing/plans/P-ANNUAL", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(annualPlan)
	})
	mux.HandleFunc("/v1/billing/plans/P-MONTHLY", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(monthlyPlan)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	baseCfg := func(logBuf *bytes.Buffer) Config {
		cfg := paypalTestConfig(srv.URL)
		cfg.AuthMode = "token"
		cfg.Token = "dev-token"
		cfg.Billing = true
		cfg.Logger = slog.New(slog.NewTextHandler(logBuf, nil))
		return cfg
	}

	// Matching PayPal plans pass.
	var okLog bytes.Buffer
	okCfg := VerifyBillingOfferAtStartup(context.Background(), baseCfg(&okLog))
	if len(okCfg.BillingOfferErrors) != 0 {
		t.Fatalf("matching PayPal offer failed: %+v", okCfg.BillingOfferErrors)
	}
	if got := okCfg.ConfiguredPaymentProviders(); len(got) != 1 || got[0] != "paypal" {
		t.Fatalf("ConfiguredPaymentProviders = %v, want [paypal]", got)
	}

	cases := []struct {
		name   string
		mutate func()
		want   string
	}{
		{
			name:   "missing 14-day trial",
			mutate: func() { annualPlan = makePlan("P-ANNUAL", "YEAR", "34.99", "USD", false, 0, "0") },
			want:   "trial is 0 days, offer expects 14 days",
		},
		{
			name:   "wrong trial length",
			mutate: func() { annualPlan = makePlan("P-ANNUAL", "YEAR", "34.99", "USD", true, 7, "0") },
			want:   "trial is 7 days, offer expects 14 days",
		},
		{
			name:   "paid trial",
			mutate: func() { annualPlan = makePlan("P-ANNUAL", "YEAR", "34.99", "USD", true, 14, "1.00") },
			want:   "trial is not free",
		},
		{
			name:   "wrong amount",
			mutate: func() { monthlyPlan = makePlan("P-MONTHLY", "MONTH", "4.99", "USD", true, 14, "0") },
			want:   "amount is 499 minor units, offer expects 399",
		},
		{
			name:   "wrong currency",
			mutate: func() { monthlyPlan = makePlan("P-MONTHLY", "MONTH", "3.99", "EUR", true, 14, "0") },
			want:   `currency is "EUR"`,
		},
		{
			name:   "wrong interval",
			mutate: func() { annualPlan = makePlan("P-ANNUAL", "MONTH", "34.99", "USD", true, 14, "0") },
			want:   "interval is 1 MONTH, offer expects 1 YEAR",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			annualPlan = makePlan("P-ANNUAL", "YEAR", "34.99", "USD", true, 14, "0")
			monthlyPlan = makePlan("P-MONTHLY", "MONTH", "3.99", "USD", true, 14, "0")
			tc.mutate()

			var logBuf bytes.Buffer
			cfg := VerifyBillingOfferAtStartup(context.Background(), baseCfg(&logBuf))
			if msg := cfg.BillingOfferErrors["paypal"]; !strings.Contains(msg, tc.want) {
				t.Fatalf("BillingOfferErrors[paypal] = %q, want substring %q", msg, tc.want)
			}
			if !strings.Contains(strings.ReplaceAll(logBuf.String(), `\"`, `"`), tc.want) {
				t.Fatalf("startup log = %q, want substring %q", logBuf.String(), tc.want)
			}
			if got := cfg.ConfiguredPaymentProviders(); len(got) != 0 {
				t.Fatalf("mismatched PayPal provider still advertised: %v", got)
			}

			// Checkout refuses to sell on PayPal when verification failed.
			store := openTestStore(t)
			user := authUserFromToken("dev-token")
			seedSyncUser(t, store, user.ID, time.Now().UTC())
			h := NewMux(cfg, store)
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout?provider=paypal", strings.NewReader(`{"interval":"annual"}`))
			req.Header.Set("Authorization", "Bearer dev-token")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusPreconditionFailed {
				t.Fatalf("paypal checkout status = %d body %q, want 412", rr.Code, rr.Body.String())
			}
		})
	}
}
