// SPDX-License-Identifier: MIT

package smartengine

import (
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/textutil"
)

func init() {
	register("SMART-BL16", bl16PriceCreep)
}

const (
	// priceCreepCycles is N — the number of consecutive cycles a recurring must
	// post above its expected amount before the creep is trusted (not one-off).
	priceCreepCycles = 2
	// priceCreepTolBps is the tolerance band above expected that still counts as
	// "on price" — 1% (100 basis points) absorbs rounding and tiny variation.
	priceCreepTolBps = 100
	// priceCreepMinExpected ignores trivial recurrings where a few cents of
	// creep isn't worth a flag.
	priceCreepMinExpected = 5_00
	// priceCreepLookback is how many cycles back the detector scans.
	priceCreepLookback = priceCreepCycles + 2
	// priceCreepMaxRatio caps a plausible creep at 3× the expected amount: a
	// "charge" that far above the set price is almost certainly a different
	// purchase mis-matched into the bill's window, not the bill's new price.
	priceCreepMaxRatio = 3
)

// priceCreepAdvice and priceCreepActionLabel are the engine's user-facing copy,
// kept as constants (this pure package cannot call uistate.T).
const (
	priceCreepAdvice      = "Accept the new price or make it a task to cancel or downgrade."
	priceCreepActionLabel = "Review the price"
)

// Creep is one detected price-creep finding: a recurring whose matched actual
// charges have run above its expected amount for priceCreepCycles cycles. All
// amounts are minor units of Currency, magnitudes (positive).
type Creep struct {
	Currency      string
	RecurringID   string
	Label         string
	ExpectedMinor int64
	NewMinor      int64 // most recent cycle's actual charge
	Cycles        int   // consecutive cycles above expected (>= priceCreepCycles)
	CategoryID    string
}

// DetectCreep finds recurrings charging above their expected amount for
// priceCreepCycles consecutive cycles (within priceCreepTolBps tolerance). It is
// pure and deterministic; the accept-flow screen and the engine both read it so
// detection lives in one place. Findings are sorted by recurring id for a stable
// order.
func DetectCreep(in Input) []Creep {
	if len(in.Recurring) == 0 {
		return nil
	}
	type creepTxn struct {
		txn    domain.Transaction
		absAmt int64
		posted bool
		linked string
		isLink bool
	}
	hasNow := !in.Now.IsZero()
	var today time.Time
	if hasNow {
		today = dateutil.CalendarDayUTC(in.Now)
	}
	expenses := make([]creepTxn, 0, len(in.Transactions)/2)
	byCategory := map[string][]int{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		posted := !hasNow || !dateutil.CalendarDayUTC(t.Date).After(today)
		linked, isLink := linkedItem(t)
		idx := len(expenses)
		expenses = append(expenses, creepTxn{
			txn:    t,
			absAmt: abs64(t.Amount.Amount),
			posted: posted,
			linked: linked,
			isLink: isLink,
		})
		if posted && t.CategoryID != "" {
			byCategory[t.CategoryID] = append(byCategory[t.CategoryID], idx)
		}
	}

	var out []Creep
	for _, r := range in.Recurring {
		if !r.Amount.IsNegative() {
			continue // only expenses creep
		}
		expected, ok := in.inBase(abs64(r.Amount.Amount), r.Amount.Currency)
		if !ok || expected < priceCreepMinExpected {
			continue
		}
		bounds := recentCycleBoundaries(r, in.Now, priceCreepLookback)
		if len(bounds) < priceCreepCycles+1 {
			continue
		}
		threshold := expected + expected*priceCreepTolBps/10000
		if threshold <= expected {
			threshold = expected + 1
		}
		var known map[string]bool
		if catIdxs := byCategory[r.CategoryID]; r.CategoryID != "" && len(catIdxs) > 0 {
			for _, idx := range catIdxs {
				ct := &expenses[idx]
				if ct.isLink && ct.linked != r.ID {
					continue
				}
				if base, ok := in.inBase(ct.absAmt, ct.txn.Amount.Currency); ok && base <= threshold && expected-base <= threshold-expected {
					if key := payeebase.Key(ct.txn); key != "" {
						if known == nil {
							known = map[string]bool{}
						}
						known[key] = true
					}
				}
			}
		}

		// Bucket matching charges across all lookback cycles in a single pass.
		numCycles := len(bounds) - 1
		oldest, newest := bounds[numCycles], bounds[0]
		best := make([]int64, numCycles)
		bestDist := make([]int64, numCycles)
		bestByLabel := make([]bool, numCycles)
		for i := range bestDist {
			bestDist[i] = -1
		}
		for i := range expenses {
			ct := &expenses[i]
			t := ct.txn
			if t.Date.Before(oldest) || !t.Date.Before(newest) {
				continue
			}
			if ct.isLink && ct.linked != r.ID {
				continue // it paid another bill
			}
			// Find cycle k in [1, numCycles] where bounds[k] <= t.Date < bounds[k-1].
			k := 0
			for c := 1; c <= numCycles; c++ {
				if !t.Date.Before(bounds[c]) {
					k = c
					break
				}
			}
			if k == 0 {
				continue
			}
			byLabel := ct.isLink || textutil.Names(txnLabel(t), r.Label)
			if !byLabel && (t.CategoryID != r.CategoryID || !known[payeebase.Key(t)]) {
				continue
			}
			base, ok := in.inBase(ct.absAmt, t.Amount.Currency)
			if !ok {
				continue
			}
			dist := base - expected
			if dist < 0 {
				dist = -dist
			}
			slot := k - 1
			switch {
			case bestDist[slot] < 0,
				byLabel && !bestByLabel[slot],
				byLabel == bestByLabel[slot] && dist < bestDist[slot]:
				best[slot], bestDist[slot], bestByLabel[slot] = base, dist, byLabel
			}
		}

		// Walk completed cycles most-recent-first.
		consecutive := 0
		var newestAmt int64
		for slot := 0; slot < numCycles; slot++ {
			if bestDist[slot] < 0 {
				break // a cycle with no matched charge breaks the streak
			}
			actual := best[slot]
			if actual <= threshold || actual > expected*priceCreepMaxRatio {
				break // on-price, or implausibly high (a mis-match, not a creep)
			}
			if consecutive == 0 {
				newestAmt = actual
			}
			consecutive++
		}
		if consecutive >= priceCreepCycles {
			out = append(out, Creep{
				Currency: in.Base, RecurringID: r.ID, Label: r.Label, ExpectedMinor: expected,
				NewMinor: newestAmt, Cycles: consecutive, CategoryID: r.CategoryID,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].RecurringID < out[j].RecurringID })
	return out
}

// CreepInOwnCurrency is DetectCreep with every recurring compared in its own currency, because a
// change of the exchange rate is not a change of the price. Findings are sorted by currency, then id.
func CreepInOwnCurrency(in Input) []Creep {
	byCurrency := map[string][]domain.Recurring{}
	for _, r := range in.Recurring {
		byCurrency[r.Amount.Currency] = append(byCurrency[r.Amount.Currency], r)
	}
	if len(byCurrency) == 0 {
		return nil
	}
	// Only negative non-transfer transactions affect DetectCreep.
	expenses := make([]domain.Transaction, 0, len(in.Transactions)/2)
	for _, t := range in.Transactions {
		if !t.IsTransfer() && t.Amount.IsNegative() {
			expenses = append(expenses, t)
		}
	}
	var out []Creep
	for _, code := range slices.Sorted(maps.Keys(byCurrency)) {
		own := in
		own.Base, own.Recurring, own.Transactions = code, byCurrency[code], nil
		allSame := true
		for _, t := range expenses {
			if t.Amount.Currency != code {
				allSame = false
				break
			}
		}
		if allSame {
			own.Transactions = expenses
		} else {
			own.Transactions = make([]domain.Transaction, 0, len(expenses))
			for _, t := range expenses {
				if t.Amount.Currency == code {
					own.Transactions = append(own.Transactions, t)
				} else if _, err := currency.ConvertBetween(t.Amount.Amount, t.Amount.Currency, code, in.Rates); err == nil {
					own.Transactions = append(own.Transactions, t)
				}
			}
		}
		out = append(out, DetectCreep(own)...)
	}
	return out
}

// SMART-BL16 — Price-creep watch. Surfaces DetectCreep findings as insights. The
// dismissal Key encodes the new price level, so if the price climbs further the
// Key changes and the insight re-appears (a dismissal only silences the level the
// user acknowledged).
func bl16PriceCreep(in Input) []smart.Insight {
	var out []smart.Insight
	for _, c := range DetectCreep(in) {
		delta := c.NewMinor - c.ExpectedMinor
		// Copy is assembled as locals: this package is pure (no syscall/js) and
		// cannot call uistate.T, so its insight strings are built here like every
		// other smartengine engine's.
		title := c.Label + " has crept up to " + in.hmoney(c.NewMinor)
		detail := c.Label + " is set at " + in.hmoney(c.ExpectedMinor) + " but the last " +
			plural(int64(c.Cycles), "cycle") + " charged about " + in.hmoney(c.NewMinor) +
			" — roughly " + in.hmoney(delta) + " more each time. " + priceCreepAdvice
		actionLabel := priceCreepActionLabel
		out = append(out, smart.Insight{
			Feature: "SMART-BL16",
			Page:    smart.PageBills,
			// Level-encoded key: a further increase (new NewMinor) re-flags.
			Key:      "SMART-BL16:" + c.RecurringID + ":" + itoa64(c.NewMinor),
			Title:    title,
			Detail:   detail,
			Severity: smart.SeverityWarn,
		}.WithAmount(in.baseMoney(delta)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Label: actionLabel,
				Route: "/recurring", RelatedType: "bill", RelatedID: c.RecurringID}))
	}
	return out
}

// matchedInWindow returns the magnitude (base minor) of the single debit that
// best represents the recurring's charge within [from, to), and whether one
// matched. A bill's cycle charge is ONE transaction, so candidates are never
// summed — a shared category (two tax installments, several streaming services)
// must not read as one bill "charging" their total. Charges that were linked to the
// recurring or name its label are trusted first. The fallback are those of its category
// from a payee in known, because somebody else in the same category says nothing about
// its price. Among candidates, the amount CLOSEST to the expected amount
// wins — the bill's own charge, not a bigger neighbor in the same category.
func matchedInWindow(in Input, r domain.Recurring, known map[string]bool, from, to time.Time) (int64, bool) {
	expected, _ := in.inBase(abs64(r.Amount.Amount), r.Amount.Currency) // DetectCreep asked for the rate
	best, bestDist := int64(0), int64(-1)
	bestByLabel := false
	consider := func(mag int64, byLabel bool) {
		dist := mag - expected
		if dist < 0 {
			dist = -dist
		}
		// A label match always beats a category-only match; within the same
		// tier, nearest-to-expected wins.
		switch {
		case bestDist < 0,
			byLabel && !bestByLabel,
			byLabel == bestByLabel && dist < bestDist:
			best, bestDist, bestByLabel = mag, dist, byLabel
		}
	}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		if t.Date.Before(from) || !t.Date.Before(to) {
			continue
		}
		linked, isLinked := linkedItem(t)
		if isLinked && linked != r.ID {
			continue // it paid another bill
		}
		byLabel := isLinked || textutil.Names(txnLabel(t), r.Label)
		if !byLabel && (t.CategoryID != r.CategoryID || !known[payeebase.Key(t)]) {
			continue
		}
		if base, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency); ok {
			consider(base, byLabel)
		}
	}
	return best, bestDist >= 0
}

// postedTransactions returns the transactions dated on or before today. Entries dated for a later
// day have not been charged yet and say nothing about a bill's price (#743).
func postedTransactions(in Input) []domain.Transaction {
	if in.Now.IsZero() {
		return in.Transactions
	}
	today := dateutil.CalendarDayUTC(in.Now)
	out := make([]domain.Transaction, 0, len(in.Transactions))
	for _, t := range in.Transactions {
		if !dateutil.CalendarDayUTC(t.Date).After(today) {
			out = append(out, t)
		}
	}
	return out
}

// oldPricePayees returns who in the recurring's category has charged its expected amount before. Such a
// payee may be the one that bills it under another name, like "Internet" for what the bank calls by the
// name of the provider.
func oldPricePayees(in Input, r domain.Recurring, expected, threshold int64) map[string]bool {
	out := map[string]bool{}
	if r.CategoryID == "" {
		return out
	}
	for _, t := range postedTransactions(in) {
		if t.IsTransfer() || !t.Amount.IsNegative() || t.CategoryID != r.CategoryID {
			continue
		}
		if linked, isLinked := linkedItem(t); isLinked && linked != r.ID {
			continue
		}
		if base, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency); ok && base <= threshold && expected-base <= threshold-expected {
			out[payeebase.Key(t)] = true
		}
	}
	delete(out, "")
	return out
}

// recentCycleBoundaries returns up to count+1 cycle boundaries for a recurring,
// descending (most recent on-or-before now first), so consecutive completed
// cycles can be bucketed as [bounds[k], bounds[k-1]). It anchors on NextDue (or
// now when unset) and steps back one cadence at a time.
func recentCycleBoundaries(r domain.Recurring, now time.Time, count int) []time.Time {
	if r.NextDue.IsZero() {
		r.NextDue = now
	}
	anchor := r.NextDue
	// Walk the anchor down to the most recent boundary on-or-before now.
	b := anchor
	for b.After(now) {
		b = r.DueBefore(b)
	}
	// If the anchor was already far in the past, walk it up to just-before now.
	for {
		nxt := r.DueAfter(b)
		if nxt.After(now) {
			break
		}
		b = nxt
	}
	out := []time.Time{b}
	for i := 0; i < count; i++ {
		b = r.DueBefore(b)
		out = append(out, b)
	}
	return out
}
