// SPDX-License-Identifier: MIT

package txnfilter

import (
	"math"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SortKeys are the columns the ledger can be ordered by, in display order.
var SortKeys = []string{"date", "amount", "payee", "category", "account", "source"}

// Sort directions.
const (
	Asc  = "asc"
	Desc = "desc"
)

// DefaultSortKey is the column the ledger falls back to: newest first.
const DefaultSortKey = "date"

// EffectiveSort returns the key and direction the ledger should ACTUALLY order by,
// given which sortable columns the user currently has on screen.
//
// Four of the six sortable columns can be hidden (Amount, Account, Category,
// Source), and hiding one used to leave its sort in force: the rows stayed ordered
// by a column that was no longer there, NO header showed a sort indicator, and the
// state survived a reload. A table whose order corresponds to nothing on screen is
// the same defect as a period label over the wrong month — the order is applied,
// and the page never says so.
//
// The stored preference is deliberately left alone. Falling back is a display
// decision, so re-showing the column restores the sort the user chose rather than
// silently discarding it the moment they freed up some width.
//
// hidden holds the sort keys whose columns are currently off; a key absent from it
// (or a nil map) is treated as visible, which is right for the columns that cannot
// be hidden at all.
func EffectiveSort(c Criteria, hidden map[string]bool) (key, dir string) {
	if c.Sort == "" || !hidden[c.Sort] {
		return c.Sort, c.Dir
	}
	return DefaultSortKey, DefaultDir(DefaultSortKey)
}

// ValidSortKey reports whether k is a known sortable column.
func ValidSortKey(k string) bool {
	for _, s := range SortKeys {
		if s == k {
			return true
		}
	}
	return false
}

// DefaultDir is the natural direction for a sort key the first time it's used:
// date and amount lead with the largest/newest first (descending), text columns
// read A→Z (ascending).
func DefaultDir(key string) string {
	switch key {
	case "date", "amount":
		return Desc
	default:
		return Asc
	}
}

// SortWithLabels returns a freshly sorted copy of txns ordered by c.Sort/c.Dir
// without re-running filter predicates. Callers that already hold a filtered
// slice can reorder it in O(M log M) instead of re-scanning the full ledger.
func SortWithLabels(txns []domain.Transaction, c Criteria, labels Labels) []domain.Transaction {
	c = c.Normalize()
	out := make([]domain.Transaction, len(txns))
	copy(out, txns)
	return sortSliceWithLabels(out, c, labels)
}

func sortSliceWithLabels(out []domain.Transaction, c Criteria, labels Labels) []domain.Transaction {
	asc := c.Dir == Asc
	if c.Sort == "amount" {
		sortByAmountInBase(out, asc, labels)
		return out
	}
	sort.SliceStable(out, func(i, j int) bool {
		if emptySortValue(out[i], c.Sort) != emptySortValue(out[j], c.Sort) {
			return !emptySortValue(out[i], c.Sort)
		}
		if k := compare(out[i], out[j], c.Sort, labels); k != 0 {
			if asc {
				return k < 0
			}
			return k > 0
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// sortByAmountInBase orders transactions by their displayed amount converted to
// the household's base currency. Conversion runs once per row; rows without an
// exchange rate always sort last regardless of direction (#558).
func sortByAmountInBase(out []domain.Transaction, asc bool, labels Labels) {
	if len(out) < 2 {
		return
	}
	base := effectiveBaseCurrency(labels.BaseCurrency)
	singleCurrency := true
	firstCur := strings.ToUpper(strings.TrimSpace(out[0].Amount.Currency))
	if labels.ToBase == nil {
		for _, t := range out[1:] {
			if strings.ToUpper(strings.TrimSpace(t.Amount.Currency)) != firstCur {
				singleCurrency = false
				break
			}
		}
	}
	type rankedRow struct {
		txn   domain.Transaction
		value int64
		known bool
	}
	ranked := make([]rankedRow, len(out))
	for i, t := range out {
		raw := displayedAmount(t)
		cur := strings.ToUpper(strings.TrimSpace(t.Amount.Currency))
		r := rankedRow{txn: t}
		switch {
		case cur == "" || cur == base || (labels.ToBase == nil && singleCurrency):
			r.value, r.known = raw, true
		case labels.ToBase != nil:
			converted, err := labels.ToBase(money.New(raw, cur))
			if err == nil && (converted.Currency == "" || strings.ToUpper(converted.Currency) == base) {
				r.value, r.known = converted.Amount, true
			}
		}
		ranked[i] = r
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.known != b.known {
			return a.known
		}
		if a.known && a.value != b.value {
			if asc {
				return a.value < b.value
			}
			return a.value > b.value
		}
		return a.txn.ID < b.txn.ID
	})
	for i, r := range ranked {
		out[i] = r.txn
	}
}

func emptySortValue(t domain.Transaction, key string) bool {
	switch key {
	case "category":
		if strings.TrimSpace(t.CategoryID) != "" {
			return false
		}
		for _, split := range t.Splits {
			if strings.TrimSpace(split.CategoryID) != "" {
				return false
			}
		}
		return true
	case "account":
		return strings.TrimSpace(t.AccountID) == ""
	default:
		return false
	}
}

// compare orders two transactions by the given key in ascending sense, returning
// -1, 0, or 1. Direction is applied by the caller.
func compare(a, b domain.Transaction, key string, l Labels) int {
	switch key {
	case "amount":
		// SIGNED, not magnitude. The Amount column displays a signed figure —
		// ($620.00) in red beside $4,700.00 in green — so ordering it by absolute
		// value means the header says "Amount ↑" while the visible numbers do not
		// ascend. Every other column here sorts by what it displays; this one was
		// the exception, and the mismatch is invisible: a −$4.50 and a +$4.50 row
		// compared EQUAL and fell through to the id tiebreak.
		//
		// It also defeated the task the sort exists for. "Show me my biggest
		// expenses" is sort-amount-ascending, and under magnitude ordering a
		// $4,700 paycheck sat beside a $4,700 mortgage payment with no way to
		// separate them by sorting. Size-regardless-of-direction is still
		// reachable, and more precisely, by pairing this with the In/Out flow
		// filter.
		//
		// The minor units are compared as they are. The ledger itself is ordered by
		// sortByAmountInBase, which knows the exchange rates.
		switch x, y := displayedAmount(a), displayedAmount(b); {
		case x < y:
			return -1
		case x > y:
			return 1
		default:
			return 0
		}
	case "payee":
		return compareFoldASCII(a.Desc, b.Desc)
	case "category":
		return compareFoldASCII(l.category(a), l.category(b))
	case "account":
		return compareFoldASCII(l.account(a), l.account(b))
	case "source":
		// Order by the display label so the column reads sensibly; untagged rows
		// ("—") sort after the named sources.
		return compareFoldASCII(a.Source.Label(), b.Source.Label())
	default: // date
		switch {
		case a.Date.Before(b.Date):
			return -1
		case a.Date.After(b.Date):
			return 1
		default:
			return 0
		}
	}
}

// displayedAmount is the figure the ledger prints for a transaction, in minor
// units. A transfer is printed as a neutral, unsigned amount whichever leg the
// row carries, so it orders as one; ordering it by the leg's sign would drop it
// among the expenses it does not look like.
func displayedAmount(t domain.Transaction) int64 {
	if !t.IsTransfer() {
		return t.Amount.Amount
	}
	magnitude, err := money.Abs(t.Amount.Amount)
	if err != nil {
		return math.MaxInt64
	}
	return magnitude
}
