// SPDX-License-Identifier: MIT

package smartengine

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/textutil"
)

// The search as it was first written, a window and a recurring at a time. referenceDetectCreep holds
// DetectCreep against it.

// matchedInWindow returns the magnitude (base minor) of the single debit that
// best represents the recurring's charge within [from, to), and whether one
// matched. A bill's cycle charge is ONE transaction, so candidates are never
// summed — a shared category (two tax installments, several streaming services)
// must not read as one bill "charging" their total. Charges that were linked to the
// recurring or name its label are trusted first. The fallback are those of its category
// from a payee in known, because somebody else in the same category says nothing about
// its price. Among candidates, the amount CLOSEST to the expected amount
// wins — the bill's own charge, not a bigger neighbor in the same category.
func matchedInWindow(in Input, r domain.Recurring, known map[string]bool, from, to time.Time) (int64, string, bool) {
	expected, _ := in.inBase(abs64(r.Amount.Amount), r.Amount.Currency) // DetectCreep asked for the rate
	best, bestDist := int64(0), int64(-1)
	bestByLabel, bestID := false, ""
	consider := func(mag int64, byLabel bool, id string) {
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
			best, bestDist, bestByLabel, bestID = mag, dist, byLabel, id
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
			consider(base, byLabel, t.ID)
		}
	}
	return best, bestID, bestDist >= 0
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
