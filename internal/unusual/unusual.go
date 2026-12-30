// SPDX-License-Identifier: MIT

// Package unusual detects explainable unusual spending using deterministic,
// local-only rules and integer minor-unit amounts.
package unusual

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Signal identifies the kind of unusual activity found.
type Signal string

const (
	// Spike is a material purchase above its robust merchant or category baseline.
	Spike Signal = "Spike"
	// PriceIncrease is a recurring merchant charge that rose for two cycles.
	PriceIncrease Signal = "PriceIncrease"
	// PossibleDoubleCharge is a same-merchant, same-amount charge within three days.
	PossibleDoubleCharge Signal = "PossibleDoubleCharge"
	// FirstTimeMerchantLarge is a material charge from a merchant with no prior history.
	FirstTimeMerchantLarge Signal = "FirstTimeMerchantLarge"
)

// Confidence is an explainability grade, not a probability.
type Confidence string

const (
	ConfidenceLow    Confidence = "low"
	ConfidenceMedium Confidence = "medium"
	ConfidenceHigh   Confidence = "high"
)

// BaselineSource identifies the transaction group used as a baseline.
type BaselineSource string

const (
	BaselineMerchant BaselineSource = "merchant"
	BaselineCategory BaselineSource = "category"
)

// Evidence contains plain, reproducible inputs behind a finding.
type Evidence struct {
	AmountMinor         int64          `json:"amount_minor"`
	CurrencyCode        string         `json:"currency_code,omitempty"`
	TypicalMinor        int64          `json:"typical_minor,omitempty"`
	DeltaMinor          int64          `json:"delta_minor,omitempty"`
	MADMinor            int64          `json:"mad_minor,omitempty"`
	Method              string         `json:"method"`
	BaselineSource      BaselineSource `json:"baseline_source,omitempty"`
	HistoryCount        int            `json:"history_count,omitempty"`
	Window              string         `json:"window,omitempty"`
	RelatedTxnIDs       []string       `json:"related_txn_ids,omitempty"`
	ExpectationEvidence []string       `json:"expectation_evidence,omitempty"`
	Confirmation        string         `json:"confirmation,omitempty"`
}

// Finding is a detector result for one transaction.
type Finding struct {
	TxnID      string     `json:"txn_id"`
	Signal     Signal     `json:"signal"`
	Confidence Confidence `json:"confidence"`
	Evidence   Evidence   `json:"evidence"`
	Suppressed bool       `json:"suppressed,omitempty"`
}

// Settings contains configurable detector thresholds.
type Settings struct {
	FirstTimeMerchantFloorMinor int64
}

// Input is one immutable ledger snapshot and the context needed for detection.
type Input struct {
	Transactions []domain.Transaction
	Categories   []domain.Category
	Accounts     []domain.Account
	Recurring    []domain.Recurring
	Goals        []domain.Goal
	Budgets      []domain.Budget
	Settings     Settings
	Now          time.Time
	Rates        currency.Rates
	// ExpectedTxnIDs carries explicit "expected" or purpose-made envelope links
	// supplied by a caller when the domain has no durable field for that marker.
	ExpectedTxnIDs map[string][]string
}

const (
	merchantMinimum = 4
	categoryMinimum = 8
	baselineMonths  = 24

	// In cents of LimitCurrency.
	firstTimeFloor  = 25000
	spreadFloor     = 500
	spikeFloor      = 5000
	spikeDeltaFloor = 2500
)

// charge is one expense under evaluation. txn points into the job's immutable
// Input.Transactions, so the many index copies of a charge stay small.
type charge struct {
	txn   *domain.Transaction
	minor int64
	key   string
	date  time.Time
	unix  int64
	nsec  int32
	// duplicate marks a canonical import duplicate. The job sets it once the
	// duplicate scan is complete, before copying the charge into its indexes.
	duplicate bool
	// recent marks charges on or after Job.recentSince (always true when recentSince is zero).
	recent bool
}

// Detect returns findings in date then transaction-ID order. No wall-clock
// value is consulted; candidates after Input.Now are ignored.
func Detect(in Input) []Finding {
	job := NewJob(in)
	for !job.Step(256) {
	}
	return job.Findings()
}

func minHistory(source BaselineSource) int {
	if source == BaselineMerchant {
		return merchantMinimum
	}
	return categoryMinimum
}

func withinWindow(date, end time.Time, months int) bool {
	if end.IsZero() {
		return true
	}
	return !date.Before(end.AddDate(0, -months, 0)) && !date.After(end)
}

func baseMinor(amount money.Money, in Input) (int64, bool) {
	abs, err := amount.AbsChecked()
	if err != nil {
		return 0, false
	}
	if in.Rates.Base == "" || amount.Currency == in.Rates.Base || strings.EqualFold(amount.Currency, in.Rates.Base) {
		return abs.Amount, true
	}
	converted, err := in.Rates.ToBase(abs)
	if err != nil {
		return 0, false
	}
	return converted.Amount, true
}

func baseCurrency(amount money.Money, in Input) string {
	if in.Rates.Base != "" {
		return strings.ToUpper(strings.TrimSpace(in.Rates.Base))
	}
	return strings.ToUpper(strings.TrimSpace(amount.Currency))
}

func sameComparisonCurrency(a, b string, in Input) bool {
	return in.Rates.Base != "" || strings.EqualFold(a, b)
}

// sortedMedian sorts v in place and returns its median (the lower-middle
// rounding of the two middle values for an even count). Callers pass a slice
// they own whose order does not matter to them.
func sortedMedian(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	mid := len(v) / 2
	if len(v)%2 == 1 {
		return v[mid]
	}
	return v[mid-1] + (v[mid]-v[mid-1])/2
}

// mulRatio is n·a/b, or the largest number when n·a has no room. a and b are above zero.
func mulRatio(n, a, b int64) int64 {
	if n > math.MaxInt64/a {
		return math.MaxInt64
	}
	return n * a / b
}

// LimitCurrency is the currency of the limits that say from what size on a charge can be unusual.
const LimitCurrency = "USD"

func currencyThreshold(minorUSD int64, code string, rates currency.Rates) (int64, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == LimitCurrency {
		return minorUSD, true
	}
	if strings.TrimSpace(rates.Base) == "" {
		return 0, false
	}
	converted, err := rates.Convert(money.New(minorUSD, LimitCurrency), code)
	if err != nil || converted.Amount < 0 {
		return 0, false
	}
	return converted.Amount, true
}

func comparisonCurrency(amount money.Money, in Input) string {
	if strings.TrimSpace(in.Rates.Base) != "" {
		return in.Rates.Base
	}
	return amount.Currency
}

func increaseThresholdFor(expected int64, amount money.Money, in Input) int64 {
	floor, _ := currencyThreshold(200, comparisonCurrency(amount, in), in.Rates)
	return max(mulRatio(expected, 10, 100), floor)
}

func stableAmounts(values []int64, typical int64, amount money.Money, in Input) bool {
	tolerance := increaseThresholdFor(typical, amount, in)
	for _, value := range values {
		if value < typical-tolerance || value > typical+tolerance {
			return false
		}
	}
	return true
}

func amountNear(a, b, tolerance int64) bool {
	if a >= b {
		return a-b <= tolerance
	}
	return b-a <= tolerance
}

func cadenceGapMatched(a, b, c time.Time) bool {
	first := int64(b.Sub(a) / (24 * time.Hour))
	second := int64(c.Sub(b) / (24 * time.Hour))
	if first < 1 || first > 400 || second < 1 || second > 400 {
		return false
	}
	center := (first + second) / 2
	tolerance := max(3, mulRatio(center, 15, 100))
	return first >= center-tolerance && first <= center+tolerance && second >= center-tolerance && second <= center+tolerance
}
