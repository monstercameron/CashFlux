// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// VerifyBillingOfferAtStartup compares every configured payment provider's
// prices and plans against cloudoffer.Current(). Any provider whose live price,
// currency, billing interval, or trial disagrees with the offer is logged and
// recorded in cfg.BillingOfferErrors so checkout refuses to sell on it while
// existing subscribers continue to sync.
func VerifyBillingOfferAtStartup(ctx context.Context, cfg Config) Config {
	if !cfg.Billing {
		return cfg
	}
	failures := VerifyBillingOffer(ctx, cfg, cloudoffer.Current())
	if len(failures) == 0 {
		return cfg
	}
	next := make(map[string]string, len(cfg.BillingOfferErrors)+len(failures))
	for k, v := range cfg.BillingOfferErrors {
		next[k] = v
	}
	for provider, err := range failures {
		next[provider] = err.Error()
		if cfg.Logger != nil {
			cfg.Logger.Error("billing offer mismatch; refusing to sell through provider",
				"provider", provider,
				"error", err,
			)
		}
	}
	cfg.BillingOfferErrors = next
	return cfg
}

// VerifyBillingOffer checks each configured payment provider's annual and
// monthly prices/plans against offer. It returns a map of provider name to the
// mismatch error for every provider that failed verification.
func VerifyBillingOffer(ctx context.Context, cfg Config, offer cloudoffer.Offer) map[string]error {
	failures := map[string]error{}
	if (stripeProvider{}).Configured(cfg) {
		if err := verifyStripeOffer(ctx, cfg, offer); err != nil {
			failures["stripe"] = err
		}
	}
	if (paypalProvider{}).Configured(cfg) {
		if err := verifyPayPalOffer(ctx, cfg, offer); err != nil {
			failures["paypal"] = err
		}
	}
	return failures
}

type stripePriceObject struct {
	ID         string `json:"id"`
	Active     *bool  `json:"active"`
	Currency   string `json:"currency"`
	UnitAmount int64  `json:"unit_amount"`
	Recurring  *struct {
		Interval        string `json:"interval"`
		IntervalCount   int    `json:"interval_count"`
		TrialPeriodDays *int   `json:"trial_period_days"`
	} `json:"recurring"`
}

func verifyStripeOffer(ctx context.Context, cfg Config, offer cloudoffer.Offer) error {
	type target struct {
		label    string
		id       string
		price    money.Money
		interval string
	}
	var targets []target
	if id := strings.TrimSpace(cfg.StripePriceAnnual); id != "" {
		targets = append(targets, target{"annual", id, offer.Year, "year"})
	}
	if id := strings.TrimSpace(cfg.StripePriceMonthly); id != "" {
		targets = append(targets, target{"monthly", id, offer.Month, "month"})
	}
	if len(targets) == 0 {
		return fmt.Errorf("stripe has no annual or monthly price id configured")
	}
	for _, t := range targets {
		got, err := stripeGetPrice(ctx, cfg, t.id)
		if err != nil {
			return fmt.Errorf("stripe %s price %q lookup failed: %w", t.label, t.id, err)
		}
		if err := checkStripePrice(t.label, t.id, got, t.price, t.interval, offer.TrialDays); err != nil {
			return err
		}
	}
	return nil
}

func stripeGetPrice(ctx context.Context, cfg Config, priceID string) (stripePriceObject, error) {
	if !validPayPalResourceID(priceID) {
		return stripePriceObject{}, fmt.Errorf("stripe price id %q is invalid", priceID)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.StripeAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.stripe.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/prices/"+priceID, nil)
	if err != nil {
		return stripePriceObject{}, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.StripeSecretKey))
	resp, err := stripeHTTPClient.Do(req)
	if err != nil {
		return stripePriceObject{}, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return stripePriceObject{}, fmt.Errorf("stripe status %d: %s", resp.StatusCode, stripeErrorMessage(data))
	}
	var out stripePriceObject
	if err := json.Unmarshal(data, &out); err != nil {
		return stripePriceObject{}, err
	}
	return out, nil
}

func checkStripePrice(label, priceID string, got stripePriceObject, wantPrice money.Money, wantInterval string, wantTrialDays int) error {
	if got.Active != nil && !*got.Active {
		return fmt.Errorf("stripe %s price %q is inactive", label, priceID)
	}
	if !strings.EqualFold(strings.TrimSpace(got.Currency), wantPrice.Currency) {
		return fmt.Errorf("stripe %s price %q currency is %q, offer expects %q", label, priceID, got.Currency, wantPrice.Currency)
	}
	if got.UnitAmount != wantPrice.Amount {
		return fmt.Errorf("stripe %s price %q amount is %d minor units, offer expects %d", label, priceID, got.UnitAmount, wantPrice.Amount)
	}
	if got.Recurring == nil {
		return fmt.Errorf("stripe %s price %q is not recurring", label, priceID)
	}
	if !strings.EqualFold(strings.TrimSpace(got.Recurring.Interval), wantInterval) || got.Recurring.IntervalCount != 1 {
		return fmt.Errorf("stripe %s price %q interval is %d %s, offer expects 1 %s",
			label, priceID, got.Recurring.IntervalCount, got.Recurring.Interval, wantInterval)
	}
	if got.Recurring.TrialPeriodDays != nil && *got.Recurring.TrialPeriodDays > 0 && *got.Recurring.TrialPeriodDays != wantTrialDays {
		return fmt.Errorf("stripe %s price %q trial is %d days, offer expects %d days",
			label, priceID, *got.Recurring.TrialPeriodDays, wantTrialDays)
	}
	return nil
}

type paypalPlanObject struct {
	ID            string               `json:"id"`
	Status        string               `json:"status"`
	BillingCycles []paypalBillingCycle `json:"billing_cycles"`
}

type paypalBillingCycle struct {
	TenureType  string `json:"tenure_type"`
	Sequence    int    `json:"sequence"`
	TotalCycles int    `json:"total_cycles"`
	Frequency   struct {
		IntervalUnit  string `json:"interval_unit"`
		IntervalCount int    `json:"interval_count"`
	} `json:"frequency"`
	PricingScheme struct {
		FixedPrice struct {
			Value        string `json:"value"`
			CurrencyCode string `json:"currency_code"`
		} `json:"fixed_price"`
	} `json:"pricing_scheme"`
}

func verifyPayPalOffer(ctx context.Context, cfg Config, offer cloudoffer.Offer) error {
	type target struct {
		label string
		id    string
		price money.Money
		unit  string
	}
	var targets []target
	if id := strings.TrimSpace(cfg.PayPalPlanAnnual); id != "" {
		targets = append(targets, target{"annual", id, offer.Year, "YEAR"})
	}
	if id := strings.TrimSpace(cfg.PayPalPlanMonthly); id != "" {
		targets = append(targets, target{"monthly", id, offer.Month, "MONTH"})
	}
	if len(targets) == 0 {
		return fmt.Errorf("paypal has no annual or monthly plan id configured")
	}
	token, err := paypalAccessToken(ctx, cfg)
	if err != nil {
		return fmt.Errorf("paypal auth failed while verifying plans: %w", err)
	}
	for _, t := range targets {
		if !validPayPalResourceID(t.id) {
			return fmt.Errorf("paypal %s plan id %q is invalid", t.label, t.id)
		}
		var plan paypalPlanObject
		if _, err := paypalDoWithConfig(ctx, cfg, token, http.MethodGet, "/v1/billing/plans/"+t.id, nil, &plan); err != nil {
			return fmt.Errorf("paypal %s plan %q lookup failed: %w", t.label, t.id, err)
		}
		if err := checkPayPalPlan(t.label, t.id, plan, t.price, t.unit, offer.TrialDays); err != nil {
			return err
		}
	}
	return nil
}

func checkPayPalPlan(label, planID string, got paypalPlanObject, wantPrice money.Money, wantUnit string, wantTrialDays int) error {
	if status := strings.ToUpper(strings.TrimSpace(got.Status)); status != "" && status != "ACTIVE" {
		return fmt.Errorf("paypal %s plan %q status is %q, expected ACTIVE", label, planID, got.Status)
	}
	decimals := currency.Decimals(wantPrice.Currency)
	var regular *paypalBillingCycle
	trialDays := 0
	for i := range got.BillingCycles {
		c := &got.BillingCycles[i]
		switch strings.ToUpper(strings.TrimSpace(c.TenureType)) {
		case "REGULAR":
			if regular != nil {
				return fmt.Errorf("paypal %s plan %q has multiple regular billing cycles", label, planID)
			}
			regular = c
		case "TRIAL":
			days, err := paypalTrialCycleDays(*c, wantPrice.Currency, decimals)
			if err != nil {
				return fmt.Errorf("paypal %s plan %q trial cycle: %w", label, planID, err)
			}
			trialDays += days
		}
	}
	if regular == nil {
		return fmt.Errorf("paypal %s plan %q has no regular billing cycle", label, planID)
	}
	unit := strings.ToUpper(strings.TrimSpace(regular.Frequency.IntervalUnit))
	if unit != wantUnit || regular.Frequency.IntervalCount != 1 {
		return fmt.Errorf("paypal %s plan %q interval is %d %s, offer expects 1 %s",
			label, planID, regular.Frequency.IntervalCount, regular.Frequency.IntervalUnit, wantUnit)
	}
	code := strings.TrimSpace(regular.PricingScheme.FixedPrice.CurrencyCode)
	if !strings.EqualFold(code, wantPrice.Currency) {
		return fmt.Errorf("paypal %s plan %q currency is %q, offer expects %q", label, planID, code, wantPrice.Currency)
	}
	minor, err := money.ParseMinor(regular.PricingScheme.FixedPrice.Value, decimals)
	if err != nil {
		return fmt.Errorf("paypal %s plan %q price %q is invalid: %w", label, planID, regular.PricingScheme.FixedPrice.Value, err)
	}
	if minor != wantPrice.Amount {
		return fmt.Errorf("paypal %s plan %q amount is %d minor units, offer expects %d", label, planID, minor, wantPrice.Amount)
	}
	if trialDays != wantTrialDays {
		return fmt.Errorf("paypal %s plan %q trial is %d days, offer expects %d days", label, planID, trialDays, wantTrialDays)
	}
	return nil
}

func paypalTrialCycleDays(c paypalBillingCycle, wantCurrency string, decimals int) (int, error) {
	if c.TotalCycles <= 0 || c.Frequency.IntervalCount <= 0 {
		return 0, fmt.Errorf("must have positive total_cycles and interval_count")
	}
	if val := strings.TrimSpace(c.PricingScheme.FixedPrice.Value); val != "" {
		if code := strings.TrimSpace(c.PricingScheme.FixedPrice.CurrencyCode); code != "" && !strings.EqualFold(code, wantCurrency) {
			return 0, fmt.Errorf("currency is %q, expected %q", code, wantCurrency)
		}
		minor, err := money.ParseMinor(val, decimals)
		if err != nil {
			return 0, fmt.Errorf("price %q is invalid: %w", val, err)
		}
		if minor != 0 {
			return 0, fmt.Errorf("trial is not free (%d minor units)", minor)
		}
	}
	unit := strings.ToUpper(strings.TrimSpace(c.Frequency.IntervalUnit))
	switch unit {
	case "DAY":
		return c.Frequency.IntervalCount * c.TotalCycles, nil
	case "WEEK":
		return c.Frequency.IntervalCount * 7 * c.TotalCycles, nil
	default:
		return 0, fmt.Errorf("unsupported trial unit %q", c.Frequency.IntervalUnit)
	}
}
