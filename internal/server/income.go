// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"fmt"
	"strings"
	"time"
)

// The plans the checkout sells, by the names it stores, and what they cost. The Plans page of the app
// says the same prices.
const (
	planMonthly = "personal_monthly"
	planAnnual  = "personal_annual"

	monthlyPriceCents = 399  // a month
	annualPriceCents  = 3499 // a year
	priceCurrency     = "USD"
)

// manualProvider marks a subscription that an operator made. Nobody pays for it.
const manualProvider = "manual"

// SubscriptionIncome is what subscriptions bring in per month before fees.
type SubscriptionIncome struct {
	// Cents counts every subscription that is active and paid for at the price of its plan, a yearly
	// one as a twelfth. It is added up exactly and rounded once, half up.
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
	// Unpriced is how many active and paid subscriptions Cents leaves out, because their plan is not
	// one of those the checkout sells.
	Unpriced int64 `json:"unpriced"`
}

// subscriptionIncome works out the income from the stored subscriptions. Trials, late payments and
// subscriptions that an operator gave away bring in nothing.
func subscriptionIncome(cfg Config, subs []Subscription) SubscriptionIncome {
	income := SubscriptionIncome{Currency: priceCurrency}
	twelfths := int64(0)
	for _, sub := range subs {
		if !strings.EqualFold(strings.TrimSpace(sub.Status), "active") || strings.EqualFold(strings.TrimSpace(sub.Provider), manualProvider) {
			continue
		}
		switch soldPlan(cfg, sub.Plan) {
		case planMonthly:
			twelfths += 12 * monthlyPriceCents
		case planAnnual:
			twelfths += annualPriceCents
		default:
			income.Unpriced++
		}
	}
	income.Cents = (twelfths + 6) / 12
	return income
}

// soldPlan returns the plan of the checkout that a stored name stands for, or "". PayPal, and a Stripe
// subscription without metadata, are stored under the id the payment service knows the plan by.
func soldPlan(cfg Config, stored string) string {
	stored = strings.TrimSpace(stored)
	for plan, names := range map[string][]string{
		planMonthly: {planMonthly, cfg.StripePriceMonthly, cfg.PayPalPlanMonthly},
		planAnnual:  {planAnnual, cfg.StripePriceAnnual, cfg.PayPalPlanAnnual},
	} {
		for _, name := range names {
			if stored != "" && stored == strings.TrimSpace(name) {
				return plan
			}
		}
	}
	return ""
}

// SubscriptionIncome works out the income from everything that is stored now, so that the overview
// and the metric always say the same.
func (s *Store) SubscriptionIncome(cfg Config) (SubscriptionIncome, error) {
	defer s.observeDB("SubscriptionIncome", time.Now())
	rows, err := s.db.Query(`SELECT provider, status, plan FROM subscriptions`)
	if err != nil {
		return SubscriptionIncome{}, fmt.Errorf("server store: subscription income: %w", err)
	}
	defer rows.Close()
	var subs []Subscription
	for rows.Next() {
		var sub Subscription
		if err := rows.Scan(&sub.Provider, &sub.Status, &sub.Plan); err != nil {
			return SubscriptionIncome{}, fmt.Errorf("server store: scan subscription income: %w", err)
		}
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return SubscriptionIncome{}, fmt.Errorf("server store: subscription income rows: %w", err)
	}
	return subscriptionIncome(cfg, subs), nil
}
