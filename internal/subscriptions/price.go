// SPDX-License-Identifier: MIT

package subscriptions

import (
	"math"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PriceChange reports that a recurring charge's amount changed over time — the
// "your subscription went up" signal. Amounts are base-currency minor units.
type PriceChange struct {
	Name          string    // the charge's display name
	Currency      string    // base currency
	OldAmount     int64     // the prior charge amount (the run before the change)
	NewAmount     int64     // the current charge amount (the latest run)
	Delta         int64     // NewAmount − OldAmount (positive = a price rise)
	PercentChange int       // Delta as a percent of OldAmount, rounded
	ChangedAt     time.Time // the date of the first charge at the new amount
	// OldRun / NewRun are how many consecutive charges were billed at each
	// amount. They are the evidence that this is a STEP — a flat price, then a
	// different flat price — rather than a wandering series whose last two
	// entries happen to differ.
	OldRun, NewRun int
}

// minRunCharges is how many consecutive charges must share an amount for it to
// count as a price the biller was actually charging. Two is the smallest number
// that distinguishes a settled price from a single unusual month.
const minRunCharges = 2

// Increased reports whether the price went up (rather than down).
func (p PriceChange) Increased() bool { return p.Delta > 0 }

// DetectPriceChangesThrough is DetectPriceChanges over entries dated on or
// before now in now's local calendar day. Payments entered for a later day have
// not been charged yet (#743).
func DetectPriceChangesThrough(txns []domain.Transaction, rates currency.Rates, minCount int, now time.Time) ([]PriceChange, error) {
	return DetectPriceChanges(postedThrough(txns, now), rates, minCount)
}

// DetectThrough is Detect over entries dated on or before now in now's local
// calendar day (#743).
func DetectThrough(txns []domain.Transaction, rates currency.Rates, minCount int, now time.Time) ([]Subscription, error) {
	return Detect(postedThrough(txns, now), rates, minCount)
}

func postedThrough(txns []domain.Transaction, now time.Time) []domain.Transaction {
	if now.IsZero() {
		return txns
	}
	today := dateutil.CalendarDayUTC(now)
	out := make([]domain.Transaction, 0, len(txns))
	for _, t := range txns {
		if !dateutil.RecordedDay(t.Date, now).After(today) {
			out = append(out, t)
		}
	}
	return out
}

// DetectPriceChanges finds recurring charges whose amount has changed. Unlike
// Detect (which groups by name AND amount, so a price change would split into two
// separate subscriptions), this groups non-transfer expenses by normalized name
// only, confirms the series looks like a regular subscription (at least minCount
// charges whose median spacing matches a cadence), then reports the most recent
// amount transition: from the charge run before the change to the current run.
// minCount is clamped to a floor of 3 — a change needs a "before" and an "after",
// so two charges aren't enough to tell a change from a one-off. Results are
// sorted most-recent-change first (ties by name).
//
// A change must be a STEP: the OLD amount must have been billed at least twice
// in a row, so there was a settled price for the biller to have changed FROM.
// That single requirement is the difference between a price rise and variable
// spending (V-sweep C347). Previously the detector took the latest charge as
// "the new price" and walked back to the first charge with any different amount
// — so a date-night habit costing $88, $95, $102 and $96 reported "Date night
// went up 9%", comparing two arbitrary evenings. A wandering series never has a
// settled old price, so it no longer produces one.
//
// The new side is deliberately NOT held to the same bar: a subscription that has
// billed three times at $10.99 and once at $9.99 has genuinely changed, and
// waiting a second cycle to say so would trade a real alert for a rule.
// OldRun/NewRun are reported as evidence either way.
func DetectPriceChanges(txns []domain.Transaction, rates currency.Rates, minCount int) ([]PriceChange, error) {
	found, err := seriesOf(txns, rates, max(minCount, 3))
	if err != nil {
		return nil, err
	}
	var out []PriceChange
	for _, s := range found {
		// The current price is the latest charge; walk back over the run of identical charges to find
		// where it started, then over the run before it.
		start := s.runBefore(len(s.charges))
		if start == 0 {
			continue // price never changed
		}
		before := s.runBefore(start)
		if start-before < minRunCharges {
			continue // no settled price to have changed FROM — a wandering amount
		}
		was, now := s.charges[before].amount, s.charges[start].amount
		percent, err := percentChange(was, now)
		if err != nil {
			return nil, err
		}
		out = append(out, PriceChange{
			Name:          s.name,
			Currency:      rates.Base,
			OldAmount:     was,
			NewAmount:     now,
			Delta:         now - was,
			PercentChange: percent,
			ChangedAt:     s.charges[start].date,
			OldRun:        start - before,
			NewRun:        len(s.charges) - start,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].ChangedAt.Equal(out[j].ChangedAt) {
			return out[i].ChangedAt.After(out[j].ChangedAt)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// runBefore returns where the run of charges with one amount begins that ends right before end.
func (s series) runBefore(end int) int {
	start := end - 1
	for start > 0 && s.charges[start-1].amount == s.charges[end-1].amount {
		start--
	}
	return start
}

// percentChange returns (cur − old) as a percent of old, rounded half away from
// zero with exact integer arithmetic. A non-positive old amount yields 0.
func percentChange(old, cur int64) (int, error) {
	if old <= 0 {
		return 0, nil
	}
	delta, err := money.Sub(cur, old)
	if err != nil {
		return 0, err
	}
	pct, err := money.MulDiv(delta, 100, old, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	if pct < int64(math.MinInt) || pct > int64(math.MaxInt) {
		return 0, money.ErrOverflow
	}
	return int(pct), nil
}
