// SPDX-License-Identifier: MIT

// Package subscriptions detects recurring charges from transaction history — the
// "what am I paying for every month" view (B25). It is a focused, pure read over
// the existing transactions (no new store): it groups identical repeated charges,
// infers a cadence from the spacing between them, and reports each subscription's
// normalized monthly and annual cost plus the next expected renewal date.
//
// Pure Go, no syscall/js; amounts are base-currency minor units (foreign charges
// are converted through the FX table), so totals across subscriptions add up.
package subscriptions

import (
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Cadence is a detected recurrence interval.
type Cadence string

const (
	CadenceWeekly  Cadence = "weekly"
	CadenceMonthly Cadence = "monthly"
	CadenceYearly  Cadence = "yearly"
)

// Subscription is one detected recurring charge.
type Subscription struct {
	Name        string    // display name (the charge's description)
	Cadence     Cadence   // inferred recurrence
	Amount      int64     // the typical charge, base-currency minor units (positive)
	Currency    string    // base currency
	Count       int       // how many occurrences were detected
	Last        time.Time // most recent occurrence
	NextRenewal time.Time // Last advanced by one cadence interval

	// Detection-evidence signals (task #52) — how tight the pattern is, so the
	// confidence assessment can say WHY it believes (or doubts) a detection.
	// AmountVarPct is the largest deviation of any charge from the median
	// amount, as a whole percent (0 = identical amounts every time).
	AmountVarPct int
	// GapVarDays is the largest deviation of any charge gap from the median
	// gap, in whole days (0 = perfectly regular spacing).
	GapVarDays int
}

// Lapsed reports whether the pattern looks no longer active: now is more than
// one full cadence interval (plus a two-week grace) past the expected next
// renewal. A COBRA premium from a 2023 layoff must not surface as a live
// subscription whose "next renewal" is years in the past.
func (s Subscription) Lapsed(now time.Time) bool {
	var interval time.Duration
	switch s.Cadence {
	case CadenceYearly:
		interval = 366 * 24 * time.Hour
	case CadenceWeekly:
		interval = 7 * 24 * time.Hour
	default:
		interval = 31 * 24 * time.Hour
	}
	return now.After(s.NextRenewal.Add(interval + 14*24*time.Hour))
}

// MonthlyAmount normalizes the charge to a per-month figure (yearly /12, weekly
// ×52/12), so subscriptions on different cadences can be compared and summed.
func (s Subscription) MonthlyAmount() int64 {
	switch s.Cadence {
	case CadenceYearly:
		return s.Amount / 12
	case CadenceWeekly:
		return s.Amount * 52 / 12
	default: // monthly
		return s.Amount
	}
}

// AnnualAmount is the charge's yearly cost.
func (s Subscription) AnnualAmount() int64 {
	switch s.Cadence {
	case CadenceYearly:
		return s.Amount
	case CadenceWeekly:
		return s.Amount * 52
	default: // monthly
		return s.Amount * 12
	}
}

// Detect finds recurring charges in txns. It considers non-transfer expenses,
// converts each to the base currency, and groups charges that share a normalized
// description and the same (converted) amount. A group qualifies as a
// subscription when it has at least minCount occurrences whose median spacing
// matches a known cadence (weekly, monthly, or yearly). minCount is clamped to a
// floor of 2 (one gap is the minimum needed to infer a cadence). Results are
// sorted by monthly cost, largest first (ties by name).
func Detect(txns []domain.Transaction, rates currency.Rates, minCount int) ([]Subscription, error) {
	found, err := seriesOf(txns, rates, max(minCount, 2))
	if err != nil {
		return nil, err
	}
	var out []Subscription
	for _, s := range found {
		last := s.charges[len(s.charges)-1]
		out = append(out, Subscription{
			Name:         s.name,
			Cadence:      s.cadence,
			Amount:       last.amount, // current price = most recent charge
			Currency:     rates.Base,
			Count:        len(s.charges),
			Last:         last.date,
			NextRenewal:  advance(last.date, s.cadence),
			AmountVarPct: s.amountSpread(),
			GapVarDays:   s.gapSpread(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		mi, mj := out[i].MonthlyAmount(), out[j].MonthlyAmount()
		if mi != mj {
			return mi > mj
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// MonthlyTotal sums the normalized monthly cost across subscriptions — the total
// recurring burden.
func MonthlyTotal(subs []Subscription) int64 {
	var sum int64
	for _, s := range subs {
		sum += s.MonthlyAmount()
	}
	return sum
}

// advance returns t moved forward by one cadence interval. A month without that day has it on its last.
func advance(t time.Time, c Cadence) time.Time {
	switch c {
	case CadenceWeekly:
		return t.AddDate(0, 0, 7)
	case CadenceYearly:
		return dateutil.AddMonthsClamped(t, 12)
	default: // monthly
		return dateutil.AddMonthsClamped(t, 1)
	}
}
