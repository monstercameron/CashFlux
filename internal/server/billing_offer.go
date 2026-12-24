// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// errBillingOfferUnavailable marks a transient failure reaching Stripe or
// PayPal while verifying prices/plans ("could not be checked") as opposed to
// an actual mismatch ("does not match").
var errBillingOfferUnavailable = errors.New("billing offer could not be checked")

type billingOfferStateKind int

const (
	billingOfferOK billingOfferStateKind = iota
	billingOfferMismatch
	billingOfferUnavailable
)

type billingOfferProviderState struct {
	kind      billingOfferStateKind
	reason    string
	attempts  int
	nextRetry time.Time
}

// BillingOfferGate tracks per-provider offer verification state and retries
// transient startup lookup failures with growing pauses at checkout so billing
// recovers automatically once Stripe or PayPal is reachable, while true
// mismatches stay refused.
type BillingOfferGate struct {
	mu      sync.Mutex
	now     func() time.Time
	base    time.Duration
	maxWait time.Duration
	states  map[string]*billingOfferProviderState
}

func newBillingOfferGate() *BillingOfferGate {
	return &BillingOfferGate{
		now:     func() time.Time { return time.Now().UTC() },
		base:    5 * time.Second,
		maxWait: 5 * time.Minute,
		states:  map[string]*billingOfferProviderState{},
	}
}

func (g *BillingOfferGate) clockNow() time.Time {
	if g != nil && g.now != nil {
		return g.now()
	}
	return time.Now().UTC()
}

func (g *BillingOfferGate) backoff(attempts int) time.Duration {
	base := g.base
	if base <= 0 {
		base = 5 * time.Second
	}
	maxWait := g.maxWait
	if maxWait < base {
		maxWait = base
	}
	pause := base
	for i := 1; i < attempts; i++ {
		if pause >= maxWait/2 {
			return maxWait
		}
		pause *= 2
	}
	if pause > maxWait {
		return maxWait
	}
	return pause
}

func (g *BillingOfferGate) hasMismatch(provider string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.states[provider]
	return st != nil && st.kind == billingOfferMismatch
}

func (g *BillingOfferGate) recordStartup(provider string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.states[provider] = &billingOfferProviderState{kind: billingOfferOK}
		return
	}
	if errors.Is(err, errBillingOfferUnavailable) {
		// Leave nextRetry zero so the first checkout retries immediately.
		g.states[provider] = &billingOfferProviderState{
			kind:   billingOfferUnavailable,
			reason: err.Error(),
		}
		return
	}
	g.states[provider] = &billingOfferProviderState{
		kind:   billingOfferMismatch,
		reason: err.Error(),
	}
}

// ensureBillingOffer verifies that providerName is allowed to sell. If startup
// verification could not reach the provider, it retries on demand (starting at
// the first checkout, then with growing pauses between failed retries) and
// permanently refuses the provider if a real mismatch is found.
func ensureBillingOffer(ctx context.Context, cfg Config, providerName string) error {
	if cfg.BillingOfferGate == nil {
		if reason := strings.TrimSpace(cfg.BillingOfferErrors[providerName]); reason != "" {
			return fmt.Errorf("billing offer does not match configured payment provider: %s", reason)
		}
		return nil
	}
	g := cfg.BillingOfferGate
	g.mu.Lock()
	st := g.states[providerName]
	if st == nil || st.kind == billingOfferOK {
		g.mu.Unlock()
		return nil
	}
	if st.kind == billingOfferMismatch {
		reason := st.reason
		g.mu.Unlock()
		return fmt.Errorf("billing offer does not match configured payment provider: %s", reason)
	}
	now := g.clockNow()
	if !st.nextRetry.IsZero() && now.Before(st.nextRetry) {
		reason := st.reason
		g.mu.Unlock()
		return fmt.Errorf("%w: %s", errBillingOfferUnavailable, reason)
	}
	g.mu.Unlock()

	err := verifyProviderOffer(ctx, cfg, providerName, cfg.EffectiveCloudOffer())

	g.mu.Lock()
	defer g.mu.Unlock()
	st = g.states[providerName]
	if st == nil {
		st = &billingOfferProviderState{}
		g.states[providerName] = st
	}
	if err == nil {
		st.kind = billingOfferOK
		st.reason = ""
		st.attempts = 0
		st.nextRetry = time.Time{}
		if cfg.Logger != nil {
			cfg.Logger.Info("billing offer verified after retry", "provider", providerName)
		}
		return nil
	}
	if errors.Is(err, errBillingOfferUnavailable) {
		st.kind = billingOfferUnavailable
		st.reason = err.Error()
		st.attempts++
		pause := g.backoff(st.attempts)
		st.nextRetry = g.clockNow().Add(pause)
		if cfg.Logger != nil {
			cfg.Logger.Warn("billing offer could not be checked; will retry later",
				"provider", providerName,
				"retry_in", pause,
				"error", err,
			)
		}
		return fmt.Errorf("%w: %s", errBillingOfferUnavailable, err.Error())
	}
	st.kind = billingOfferMismatch
	st.reason = err.Error()
	st.attempts = 0
	st.nextRetry = time.Time{}
	if cfg.Logger != nil {
		cfg.Logger.Error("billing offer does not match payment provider; refusing to sell",
			"provider", providerName,
			"error", err,
		)
	}
	return fmt.Errorf("billing offer does not match configured payment provider: %s", err.Error())
}

// VerifyBillingOfferAtStartup compares every configured payment provider's
// prices and plans against cfg.EffectiveCloudOffer(). A true mismatch ("does not
// match") is logged as an error and refuses checkout; a transient lookup
// failure ("could not be checked") is logged separately as a warning and
// retried automatically at checkout with growing pauses.
func VerifyBillingOfferAtStartup(ctx context.Context, cfg Config) Config {
	if !cfg.Billing {
		return cfg
	}
	gate := newBillingOfferGate()
	cfg.BillingOfferGate = gate

	offer := cfg.EffectiveCloudOffer()
	if !offer.Valid() {
		err := fmt.Errorf("cloud offer setting is invalid: requires positive annual and monthly prices in one valid currency and non-negative trial days")
		mismatches := map[string]string{}
		for _, provider := range []string{"stripe", "paypal"} {
			p, ok := paymentProvider(provider)
			if !ok || !p.Configured(cfg) {
				continue
			}
			gate.recordStartup(provider, err)
			mismatches[provider] = err.Error()
			if cfg.Logger != nil {
				cfg.Logger.Error("billing offer does not match payment provider; refusing to sell",
					"provider", provider,
					"error", err,
				)
			}
		}
		if len(mismatches) > 0 {
			cfg.BillingOfferErrors = mismatches
		}
		return cfg
	}

	failures := VerifyBillingOffer(ctx, cfg, offer)
	var mismatches map[string]string
	for _, provider := range []string{"stripe", "paypal"} {
		p, ok := paymentProvider(provider)
		if !ok || !p.Configured(cfg) {
			continue
		}
		err := failures[provider]
		gate.recordStartup(provider, err)
		if err == nil {
			continue
		}
		if errors.Is(err, errBillingOfferUnavailable) {
			if cfg.Logger != nil {
				cfg.Logger.Warn("billing offer could not be checked at startup; will retry at checkout",
					"provider", provider,
					"error", err,
				)
			}
			continue
		}
		if mismatches == nil {
			mismatches = make(map[string]string, len(cfg.BillingOfferErrors)+len(failures))
			for k, v := range cfg.BillingOfferErrors {
				mismatches[k] = v
			}
		}
		mismatches[provider] = err.Error()
		if cfg.Logger != nil {
			cfg.Logger.Error("billing offer does not match payment provider; refusing to sell",
				"provider", provider,
				"error", err,
			)
		}
	}
	if len(mismatches) > 0 {
		cfg.BillingOfferErrors = mismatches
	}
	return cfg
}

// VerifyBillingOffer checks each configured payment provider's annual and
// monthly prices/plans against offer. It returns a map of provider name to the
// error for every provider that failed verification.
func VerifyBillingOffer(ctx context.Context, cfg Config, offer cloudoffer.Offer) map[string]error {
	failures := map[string]error{}
	for _, name := range []string{"stripe", "paypal"} {
		p, ok := paymentProvider(name)
		if !ok || !p.Configured(cfg) {
			continue
		}
		if err := verifyProviderOffer(ctx, cfg, name, offer); err != nil {
			failures[name] = err
		}
	}
	return failures
}

func verifyProviderOffer(ctx context.Context, cfg Config, provider string, offer cloudoffer.Offer) error {
	switch provider {
	case "stripe":
		return verifyStripeOffer(ctx, cfg, offer)
	case "paypal":
		return verifyPayPalOffer(ctx, cfg, offer)
	default:
		return fmt.Errorf("unknown payment provider %q", provider)
	}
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

func isTransientOfferStatus(status int) bool {
	return status == 0 || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

func stripeGetPrice(ctx context.Context, cfg Config, priceID string) (stripePriceObject, error) {
	if !validBillingResourceID(priceID) {
		return stripePriceObject{}, fmt.Errorf("stripe price id %q is invalid", priceID)
	}
	endpoint, err := stripeAPIURL(cfg, "/prices/"+priceID, nil)
	if err != nil {
		return stripePriceObject{}, fmt.Errorf("stripe price url: %w", err)
	}
	// #nosec G704 -- stripeAPIURL restricts both the destination host and the API path.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return stripePriceObject{}, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.StripeSecretKey))
	req.Header.Set("Stripe-Version", stripeAPIVersion)
	// #nosec G704 -- req.URL was produced by the strict stripeAPIURL allowlist.
	resp, err := stripeHTTPClient.Do(req)
	if err != nil {
		return stripePriceObject{}, fmt.Errorf("%w: %w", errBillingOfferUnavailable, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		if isTransientOfferStatus(resp.StatusCode) {
			return stripePriceObject{}, fmt.Errorf("%w: stripe status %d: %s", errBillingOfferUnavailable, resp.StatusCode, stripeErrorMessage(data))
		}
		return stripePriceObject{}, fmt.Errorf("stripe status %d: %s", resp.StatusCode, stripeErrorMessage(data))
	}
	var out stripePriceObject
	if err := json.Unmarshal(data, &out); err != nil {
		return stripePriceObject{}, fmt.Errorf("%w: %w", errBillingOfferUnavailable, err)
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
		msg := err.Error()
		if !strings.Contains(msg, "status 400") && !strings.Contains(msg, "status 401") && !strings.Contains(msg, "status 403") {
			return fmt.Errorf("paypal auth failed while verifying plans: %w: %w", errBillingOfferUnavailable, err)
		}
		return fmt.Errorf("paypal auth failed while verifying plans: %w", err)
	}
	for _, t := range targets {
		if !validBillingResourceID(t.id) {
			return fmt.Errorf("paypal %s plan id %q is invalid", t.label, t.id)
		}
		var plan paypalPlanObject
		status, err := paypalDoWithConfig(ctx, cfg, token, http.MethodGet, "/v1/billing/plans/"+t.id, nil, &plan)
		if err != nil {
			if isTransientOfferStatus(status) {
				return fmt.Errorf("paypal %s plan %q lookup failed: %w: %w", t.label, t.id, errBillingOfferUnavailable, err)
			}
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
