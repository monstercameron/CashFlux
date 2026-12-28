// SPDX-License-Identifier: MIT

// Package unusual detects explainable unusual spending using deterministic,
// local-only rules and integer minor-unit amounts.
package unusual

import (
	"math"
	"slices"
	"sort"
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
func mad(values []int64, center int64) int64 {
	diffs := make([]int64, len(values))
	for i, v := range values {
		if v >= center {
			diffs[i] = v - center
		} else {
			diffs[i] = center - v
		}
	}
	return sortedMedian(diffs)
}
func mulRatio(n, a, b int64) int64 {
	if b == 0 {
		return 0
	}
	if n > math.MaxInt64/a {
		return math.MaxInt64
	}
	return n * a / b
}
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func latestIDs(history []charge, limit int) []string {
	sort.Slice(history, func(i, j int) bool {
		if !history[i].date.Equal(history[j].date) {
			return history[i].date.After(history[j].date)
		}
		return history[i].txn.ID < history[j].txn.ID
	})
	if len(history) > limit {
		history = history[:limit]
	}
	out := make([]string, len(history))
	for i, h := range history {
		out[i] = h.txn.ID
	}
	sort.Strings(out)
	return out
}

// expectationIndex answers whether a charge was planned for: a caller marker, a
// goal or sinking fund, a matching recurring bill, a purpose-made envelope, or a
// seasonal pattern. The lower-cased labels and notes are prepared once per job
// rather than once per charge.
type expectationIndex struct {
	in            Input
	goals         map[string]domain.Goal
	seasonalYears map[seasonKey]seasonMin
	sinkingFunds  map[string]bool
	recurring     []expectedRecurring
	envelopeNotes []string
	// lowerNames caches the lower-cased form of each recurrence name: a ledger
	// repeats a few hundred payees across thousands of charges.
	lowerNames map[string]string
}

// expectedRecurring is an active recurring entry with its comparison label and precomputed base amount.
type expectedRecurring struct {
	label     string
	expected  int64
	hasAmount bool
	tolerance int64
}

func newExpectationIndex(in Input, goals map[string]domain.Goal, seasonalYears map[seasonKey]seasonMin) *expectationIndex {
	x := &expectationIndex{in: in, goals: goals, seasonalYears: seasonalYears, sinkingFunds: map[string]bool{}, lowerNames: map[string]string{}}
	for _, goal := range in.Goals {
		if goal.IsSinkingFund && goal.CategoryID != "" {
			x.sinkingFunds[goal.CategoryID] = true
		}
	}
	for _, r := range in.Recurring {
		if !r.Paused {
			exp, ok := baseMinor(r.Amount, in)
			er := expectedRecurring{label: strings.ToLower(strings.TrimSpace(r.Label))}
			if ok && exp != 0 {
				er.hasAmount = true
				er.expected = exp
				er.tolerance = maxInt64(mulRatio(exp, 10, 100), 200)
			}
			x.recurring = append(x.recurring, er)
		}
	}
	for _, budget := range in.Budgets {
		if budget.Notes != "" {
			x.envelopeNotes = append(x.envelopeNotes, strings.ToLower(budget.Notes))
		}
	}
	return x
}

// expected reports whether any expectation evidence explains the charge.
func (x *expectationIndex) expected(c charge) bool {
	t := c.txn
	if len(x.in.ExpectedTxnIDs[t.ID]) > 0 {
		return true
	}
	if t.GoalID != "" {
		if _, ok := x.goals[t.GoalID]; ok {
			return true
		}
	}
	if t.CategoryID != "" && x.sinkingFunds[t.CategoryID] {
		return true
	}
	if len(x.recurring) > 0 {
		raw := recurrenceRawName(*t)
		name, ok := x.lowerNames[raw]
		if !ok {
			name = strings.ToLower(raw)
			x.lowerNames[raw] = name
		}
		for _, r := range x.recurring {
			if labelMatches(name, r.label) {
				if !r.hasAmount {
					return true
				}
				delta := c.minor - r.expected
				if delta < 0 {
					delta = -delta
				}
				if delta <= r.tolerance {
					return true
				}
			}
		}
	}
	if len(x.envelopeNotes) > 0 {
		marker := "made for " + strings.ToLower(t.ID)
		for _, notes := range x.envelopeNotes {
			if strings.Contains(notes, marker) {
				return true
			}
		}
	}
	return x.seasonalYears[seasonKey{merchant: c.key, month: t.Date.Month()}].hasTwoBefore(t.Date.Year())
}

// recurrenceRawName is the trimmed name a transaction is matched to a
// recurring label by: its subscription name, else payee, else description.
// Matching compares its lower-cased form.
func recurrenceRawName(t domain.Transaction) string {
	if name := strings.TrimSpace(t.SubscriptionName); name != "" {
		return name
	}
	if name := strings.TrimSpace(t.Payee); name != "" {
		return name
	}
	return strings.TrimSpace(t.Desc)
}

// labelMatches compares a recurrence name with a lower-cased recurring label.
func labelMatches(name, label string) bool {
	return label != "" && (name == label || strings.Contains(name, label) || strings.Contains(label, name))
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
	floor, ok := currencyThreshold(200, comparisonCurrency(amount, in), in.Rates)
	if !ok {
		return mulRatio(expected, 10, 100)
	}
	return maxInt64(mulRatio(expected, 10, 100), floor)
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
	tolerance := maxInt64(3, mulRatio(center, 15, 100))
	return first >= center-tolerance && first <= center+tolerance && second >= center-tolerance && second <= center+tolerance
}

func recurringAmountExpected(candidate charge, recurring domain.Recurring, in Input) bool {
	expected, ok := baseMinor(recurring.Amount, in)
	if !ok || expected == 0 {
		return true
	}
	delta := candidate.minor - expected
	if delta < 0 {
		delta = -delta
	}
	return delta <= maxInt64(mulRatio(expected, 10, 100), 200)
}
