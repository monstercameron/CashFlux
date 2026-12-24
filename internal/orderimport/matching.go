// SPDX-License-Identifier: MIT

package orderimport

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// DateWindowDays is how far a charge may sit from the order date and still be a
// candidate (±3 days; a card posts a day or two after the order).
const DateWindowDays = 3

// maxSubsetCharges bounds the multi-shipment subset-sum search: an order that
// posted as several card charges (one per shipment) rarely exceeds three.
const maxSubsetCharges = 3

// Charge is one candidate card transaction the matcher may assign to an order.
// AmountMinor is signed as it reads in the ledger: only an expense, which is negative, can
// have paid for an order.
type Charge struct {
	TxnID       string
	Date        time.Time
	AmountMinor int64
	Currency    string
}

// MatchKind classifies how an order matched (or didn't).
type MatchKind int

const (
	// MatchNone means no card charge (or combination) covers the order.
	MatchNone MatchKind = iota
	// MatchSingle means exactly one charge paid the order (offer the item split).
	MatchSingle
	// MatchMulti means several shipment charges together paid the order (offer an
	// XC1 order group).
	MatchMulti
)

// Match is the matcher's decision for one order: the charges that add up to its
// total, or none.
type Match struct {
	Order  Order
	Kind   MatchKind
	TxnIDs []string
}

// daysApart returns the calendar days between two dates.
func daysApart(a, b time.Time) int {
	days := int(dateutil.DayStart(a).Sub(dateutil.DayStart(b)).Hours() / 24)
	return max(days, -days)
}

// MatchOrder looks for the charge of exactly the order's total, then for up to
// maxSubsetCharges charges that add up to it, because parts are often charged when they are
// sent. Anything else is no match: a smaller charge that happens to be near is somebody else's
// coffee, not an order partly paid with a gift card. used marks charges that belong to another
// order, so none is taken twice.
//
// An order without a date only matches when a single charge in the whole ledger has its amount.
func MatchOrder(o Order, charges []Charge, used map[string]bool) Match {
	if m := matchOne(o, charges, used); m.Kind != MatchNone {
		return m
	}
	return matchParts(o, charges, used)
}

// candidates returns the unused payments in the currency and around the day of an order.
func candidates(o Order, charges []Charge, used map[string]bool) []Charge {
	var out []Charge
	for _, c := range charges {
		if c.AmountMinor < 0 && !used[c.TxnID] && (o.Currency == "" || c.Currency == "" || o.Currency == c.Currency) &&
			(o.Date.IsZero() || daysApart(o.Date, c.Date) <= DateWindowDays) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Charge) int {
		return cmp.Or(daysApart(o.Date, a.Date)-daysApart(o.Date, b.Date), cmp.Compare(a.TxnID, b.TxnID))
	})
	return out
}

// matchOne looks for one payment of exactly the total, the nearest first.
func matchOne(o Order, charges []Charge, used map[string]bool) Match {
	exact := slices.DeleteFunc(candidates(o, charges, used), func(c Charge) bool { return c.AmountMinor != -o.TotalMinor })
	if o.TotalMinor <= 0 || len(exact) == 0 || o.Date.IsZero() && len(exact) > 1 {
		return Match{Order: o}
	}
	return Match{Order: o, Kind: MatchSingle, TxnIDs: []string{exact[0].TxnID}}
}

// matchParts looks for a few payments that add up to the total.
func matchParts(o Order, charges []Charge, used map[string]bool) Match {
	if o.TotalMinor > 0 && !o.Date.IsZero() {
		near := candidates(o, charges, used)
		for size := 2; size <= maxSubsetCharges; size++ {
			if ids := findSubset(near, o.TotalMinor, size); ids != nil {
				return Match{Order: o, Kind: MatchMulti, TxnIDs: ids}
			}
		}
	}
	return Match{Order: o}
}

// findSubset returns the first size charges that add up to target, or nil. What is still open only
// shrinks, so nothing can overflow.
func findSubset(cand []Charge, target int64, size int) []string {
	if size == 0 {
		if target == 0 {
			return []string{}
		}
		return nil
	}
	for i, c := range cand {
		if c.AmountMinor < -target {
			continue
		}
		if rest := findSubset(cand[i+1:], target+c.AmountMinor, size-1); rest != nil {
			return append([]string{c.TxnID}, rest...)
		}
	}
	return nil
}

// MatchOrders matches every order and gives no charge to two of them. First each order gets a
// charge of exactly its total, so that an order in parts cannot take it; then the greatest totals
// choose their parts first. The result has the order of the input.
func MatchOrders(orders []Order, charges []Charge) []Match {
	byTotal := make([]int, len(orders))
	for i := range orders {
		byTotal[i] = i
	}
	slices.SortStableFunc(byTotal, func(a, b int) int { return cmp.Compare(orders[b].TotalMinor, orders[a].TotalMinor) })
	used := map[string]bool{}
	results := make([]Match, len(orders))
	for _, match := range []func(Order, []Charge, map[string]bool) Match{matchOne, matchParts} {
		for _, i := range byTotal {
			if results[i].Kind != MatchNone {
				continue
			}
			results[i] = match(orders[i], charges, used)
			for _, id := range results[i].TxnIDs {
				used[id] = true
			}
		}
	}
	return results
}
