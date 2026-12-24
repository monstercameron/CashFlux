// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/money"
)

var sellingConfig = Config{
	AuthMode: "token", Token: "op-token", Billing: true,
	StripePriceMonthly: "price_m", StripePriceAnnual: "price_y", PayPalPlanMonthly: "P-M", PayPalPlanAnnual: "P-Y",
}

func times(n int, sub Subscription) []Subscription {
	out := make([]Subscription, n)
	for i := range out {
		out[i] = sub
	}
	return out
}

func join(parts ...[]Subscription) []Subscription {
	var out []Subscription
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func TestSubscriptionIncome(t *testing.T) {
	monthly := Subscription{Provider: "stripe", Status: "active", Plan: "personal_monthly"}
	annual := Subscription{Provider: "stripe", Status: "active", Plan: "personal_annual"}
	with := func(sub Subscription, change func(*Subscription)) []Subscription {
		change(&sub)
		return []Subscription{sub}
	}
	for _, tt := range []struct {
		name            string
		subs            []Subscription
		cents, unpriced int64
	}{
		{"nobody", nil, 0, 0},
		{"the example of #542", join(times(6, monthly), times(4, annual)), 3560, 0},
		{"rounded once and not for each", times(12, annual), 3499, 0},
		{"one year alone", times(1, annual), 292, 0},
		{"a trial has not paid", with(monthly, func(s *Subscription) { s.Status = "trialing" }), 0, 0},
		{"a late payment is not in", with(monthly, func(s *Subscription) { s.Status = "past_due" }), 0, 0},
		{"given away by an operator", with(monthly, func(s *Subscription) { s.Provider = "manual" }), 0, 0},
		{"PayPal's own name of a plan", with(monthly, func(s *Subscription) { s.Provider, s.Plan = "paypal", "P-M" }), 399, 0},
		{"Stripe's own name of a price", with(annual, func(s *Subscription) { s.Plan = "price_y" }), 292, 0},
		{"a plan nobody knows", join(times(1, monthly), with(monthly, func(s *Subscription) { s.Plan = "monthly" })), 399, 1},
		{"no plan at all", with(monthly, func(s *Subscription) { s.Plan = " " }), 0, 1},
	} {
		got := subscriptionIncome(sellingConfig, tt.subs)
		if got != (SubscriptionIncome{Cents: tt.cents, Currency: "USD", Unpriced: tt.unpriced}) {
			t.Errorf("%s: %+v, want %d cents and %d without a price", tt.name, got, tt.cents, tt.unpriced)
		}
	}
	// Without configured ids an empty plan is still not a sold one.
	if got := soldPlan(Config{}, ""); got != "" {
		t.Errorf("an empty name is %q", got)
	}
	// Custom server offer overrides the default prices and currency.
	custom := sellingConfig
	custom.CloudOffer = cloudoffer.Offer{Year: money.New(4800, "EUR"), Month: money.New(500, "EUR"), TrialDays: 30}
	if got := subscriptionIncome(custom, join(times(1, annual), times(1, monthly))); got != (SubscriptionIncome{Cents: 900, Currency: "EUR"}) {
		t.Errorf("custom offer income = %+v, want 900 EUR", got)
	}
}

// What the checkout stores is what the income knows: a renamed plan fails here instead of being worth
// nothing.
func TestIncomeKnowsWhatTheCheckoutSells(t *testing.T) {
	for _, interval := range []string{"monthly", "annual"} {
		_, stripe, stripeErr := stripePriceForIntervalValue(sellingConfig, interval)
		_, paypal, paypalErr := paypalPlanForInterval(sellingConfig, interval)
		if stripeErr != nil || paypalErr != nil {
			t.Fatal(stripeErr, paypalErr)
		}
		for _, plan := range []string{stripe, paypal} {
			if got := subscriptionIncome(sellingConfig, []Subscription{{Provider: "stripe", Status: "active", Plan: plan}}); got.Cents == 0 || got.Unpriced != 0 {
				t.Errorf("%s stores %q, which brings in %+v", interval, plan, got)
			}
		}
	}
}

func TestOverviewAndMetricSayTheSameIncome(t *testing.T) {
	store, now := openTestStore(t), time.Now().UTC()
	subs := join(times(6, Subscription{Provider: "stripe", Status: "active", Plan: "personal_monthly"}),
		times(4, Subscription{Provider: "stripe", Status: "active", Plan: "personal_annual"}),
		times(1, Subscription{Provider: "stripe", Status: "active", Plan: "founders"}))
	for i, sub := range subs {
		id := fmt.Sprintf("u%d", i)
		if err := store.UpsertUser(User{ID: id, Provider: "github", Subject: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		sub.UserID, sub.ProviderCustomer, sub.ProviderSubscription, sub.UpdatedAt = id, "cus_"+id, "sub_"+id, now
		if err := store.PutSubscription(sub); err != nil {
			t.Fatal(err)
		}
	}
	overview := func(cfg Config) map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/admin/overview", nil)
		req.Header.Set("Authorization", "Bearer op-token")
		rr := httptest.NewRecorder()
		NewMux(cfg, store).ServeHTTP(rr, req)
		var body map[string]json.RawMessage
		if err := json.Unmarshal(rr.Body.Bytes(), &body); rr.Code != http.StatusOK || err != nil {
			t.Fatalf("status %d, %v: %s", rr.Code, err, rr.Body)
		}
		return body
	}
	cfg := sellingConfig
	cfg.Metrics = NewMetrics()
	body := overview(cfg)
	if got := string(body["income"]); got != `{"cents":3560,"currency":"USD","unpriced":1}` || string(body["estimatedMrrCents"]) != "3560" {
		t.Errorf("income = %s, for old consoles %s", got, body["estimatedMrrCents"])
	}
	// Nothing was observed since the start, and the metric has it all the same.
	var metrics strings.Builder
	cfg.Metrics.WritePrometheus(&metrics)
	for _, want := range []string{"cashflux_billing_mrr_cents 3560\n", "cashflux_billing_unpriced_subscriptions 1\n"} {
		if !strings.Contains(metrics.String(), want) {
			t.Errorf("the metrics lack %q", want)
		}
	}
	cfg.Billing = false
	if _, there := overview(cfg)["income"]; there {
		t.Error("a server that takes no payments says something about income")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	metrics.Reset()
	cfg.Metrics.WritePrometheus(&metrics)
	if strings.Contains(metrics.String(), "cashflux_billing_mrr_cents ") {
		t.Error("an income that cannot be read is given as a figure")
	}
}
